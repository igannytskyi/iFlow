package harness

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// ClaudeCode delegates a unit to the Claude Code program, headless, confined
// to the workspace, its edits accepted and its shell limited to the check
// command. Its own loop does the work; this reads its stream of steps.
type ClaudeCode struct {
	Binary string
	Model  string
	// Bounds are how much of a call and an answer the trace keeps; their
	// defaults where zero.
	Bounds tuning.Agent
}

// Name implements Executor.
func (c ClaudeCode) Name() string { return "Claude Code" }

func (c ClaudeCode) binary() string {
	if c.Binary != "" {
		return c.Binary
	}
	return "claude"
}

// Version implements Executor.
func (c ClaudeCode) Version() string {
	out, err := exec.Command(c.binary(), "--version").Output()
	if err != nil {
		return "unknown"
	}
	v := strings.TrimSpace(string(out))
	if c.Model != "" {
		v += " / " + c.Model
	}
	return v
}

const confined = `You carry out one unit of work in a repository copied for you. Change only the files in scope. Do not add or change tests unless the unit says it is the one that writes them. When you are done, say in two sentences what you changed and why.`

// Run implements Executor.
func (c ClaudeCode) Run(ctx context.Context, t Task, emit func(Event)) (Result, error) {
	allowed := []string{"Read", "Edit", "Write", "Glob", "Grep", "LS"}
	if len(t.Check) > 0 {
		// The check however the agent spells it: by its path, by its name,
		// or as ./name from the workspace.
		name := filepath.Base(t.Check[0])
		allowed = append(allowed, "Bash("+t.Check[0]+":*)", "Bash("+name+":*)", "Bash(./"+name+":*)")
	}
	args := []string{"-p", "--output-format", "stream-json", "--verbose",
		"--permission-mode", "acceptEdits", "--append-system-prompt", confined,
		"--allowedTools", strings.Join(allowed, ",")}
	if t.BudgetUSD > 0 {
		args = append(args, "--max-budget-usd", fmt.Sprint(t.BudgetUSD))
	}
	if c.Model != "" {
		args = append(args, "--model", c.Model)
	}
	cmd := exec.CommandContext(ctx, c.binary(), args...)
	cmd.Dir = t.Workspace
	cmd.Stdin = strings.NewReader(prompt(t))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return Result{Terminal: FailedSubstrate}, err
	}
	if err := cmd.Start(); err != nil {
		return Result{Terminal: FailedSubstrate}, fmt.Errorf("harness: %s: %w", c.binary(), err)
	}
	res := Result{Terminal: FailedSubstrate}
	seen := &carried{ids: map[string]bool{}, blocks: map[string]map[string]bool{}, spent: map[string]bool{}}
	started := time.Now()
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	for sc.Scan() {
		c.read(sc.Bytes(), &res, seen, emit)
	}
	werr := cmd.Wait()
	switch {
	case ctx.Err() != nil:
		res.Terminal = Cancelled
	case werr != nil && res.Terminal == FailedSubstrate:
		return res, fmt.Errorf("harness: %s ended: %w: %s", c.binary(), werr, strings.TrimSpace(stderr.String()))
	}
	res.Elapsed = time.Since(started)
	emit(Event{At: time.Now(), Kind: Ended, Detail: res.Terminal, Usage: res.Usage})
	return res, nil
}

type messageUsage struct {
	Input       int `json:"input_tokens"`
	CacheRead   int `json:"cache_read_input_tokens"`
	CacheCreate int `json:"cache_creation_input_tokens"`
	Output      int `json:"output_tokens"`
}

func (m messageUsage) of(model_ string) llm.Usage {
	return llm.Usage{Model: model_, Input: m.Input, CacheRead: m.CacheRead, CacheWrite: m.CacheCreate, Output: m.Output}
}

// carried is what a stream has said of the messages seen so far: one
// assistant message is counted once by its id however many events carry
// it, and each of its blocks is shown once.
type carried struct {
	ids    map[string]bool
	blocks map[string]map[string]bool
	spent  map[string]bool
}

// read turns one line of the program's stream into steps.
func (c ClaudeCode) read(line []byte, res *Result, seen *carried, emit func(Event)) {
	var ev struct {
		Type    string `json:"type"`
		Subtype string `json:"subtype"`
		Model   string `json:"model"`
		Message struct {
			ID      string       `json:"id"`
			Model   string       `json:"model"`
			Usage   messageUsage `json:"usage"`
			Content []struct {
				Type    string          `json:"type"`
				ID      string          `json:"id"`
				Text    string          `json:"text"`
				Name    string          `json:"name"`
				Input   json.RawMessage `json:"input"`
				Content json.RawMessage `json:"content"`
				IsError bool            `json:"is_error"`
			} `json:"content"`
		} `json:"message"`
		Result     string                     `json:"result"`
		Cost       float64                    `json:"total_cost_usd"`
		Turns      int                        `json:"num_turns"`
		IsError    bool                       `json:"is_error"`
		Usage      messageUsage               `json:"usage"`
		ModelUsage map[string]json.RawMessage `json:"modelUsage"`
	}
	if json.Unmarshal(line, &ev) != nil {
		return
	}
	now := time.Now()
	switch ev.Type {
	case "system":
		if ev.Subtype == "init" && ev.Model != "" {
			res.Usage.Model = strings.TrimSuffix(ev.Model, "[1m]")
		}
	case "assistant":
		id := ev.Message.ID
		// What this model turn cost rides on its first step, and the
		// message's usage is added once however many events carry it.
		turn := ev.Message.Usage.of(ev.Message.Model)
		if id == "" || !seen.ids[id] {
			if id != "" {
				seen.ids[id] = true
			}
			res.Turns++
			res.Usage.Input += turn.Input
			res.Usage.CacheRead += turn.CacheRead
			res.Usage.CacheWrite += turn.CacheWrite
			res.Usage.Output += turn.Output
			if res.Usage.Model == "" {
				res.Usage.Model = turn.Model
			}
		}
		shown := id != "" && seen.spent[id]
		for _, b := range ev.Message.Content {
			var sig string
			var e Event
			switch b.Type {
			case "text":
				s := strings.TrimSpace(b.Text)
				if s == "" {
					continue
				}
				sig = "text\x00" + s
				e = Event{At: now, Kind: Said, Detail: s}
			case "tool_use":
				// A call is told by its own id: two like calls of one
				// message are two steps. Only a call without one is told
				// by what it calls.
				sig = "tool\x00" + b.ID
				if b.ID == "" {
					sig = "tool\x00\x00" + b.Name + "\x00" + string(b.Input)
				}
				e = Event{At: now, Kind: Called, Tool: b.Name, Detail: brief(b.Input, c.Bounds.Filled().CallRunes)}
			default:
				continue
			}
			if id != "" && seen.blocks[id][sig] {
				continue
			}
			if id != "" {
				if seen.blocks[id] == nil {
					seen.blocks[id] = map[string]bool{}
				}
				seen.blocks[id][sig] = true
			}
			if !shown {
				e.Usage = turn
				shown = true
			}
			if e.Kind == Called {
				// Each tool call of the message is one step, however
				// many events carried it.
				res.Steps++
			}
			emit(e)
		}
		if !shown && !turn.Zero() {
			emit(Event{At: now, Kind: Spent, Usage: turn})
			shown = true
		}
		if id != "" && shown {
			seen.spent[id] = true
		}
	case "user":
		for _, b := range ev.Message.Content {
			if b.Type == "tool_result" {
				kind := Got
				if b.IsError {
					kind = Refused
				}
				emit(Event{At: now, Kind: kind, Detail: text(b.Content, c.Bounds.Filled().AnswerRunes)})
			}
		}
	case "result":
		res.Summary = ev.Result
		name := res.Usage.Model
		if len(ev.ModelUsage) > 0 {
			var names []string
			for k := range ev.ModelUsage {
				names = append(names, strings.TrimSuffix(k, "[1m]"))
			}
			slices.Sort(names)
			name = strings.Join(names, ", ")
		}
		if res.Usage.Model == "" {
			res.Usage.Model = name
		}
		res.Usage.CostUSD = ev.Cost
		switch {
		case ev.Subtype == "success" && !ev.IsError:
			res.Terminal = Candidate
		case strings.Contains(ev.Subtype, "max_budget") || strings.Contains(ev.Subtype, "max_turns"):
			res.Terminal = Exhausted
		default:
			res.Terminal = FailedTask
		}
	}
}

// brief is a tool's input, cut to one readable line of n runes.
func brief(raw json.RawMessage, n int) string {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return clip(string(raw), n)
	}
	for _, k := range []string{"file_path", "path", "command", "pattern"} {
		if v, ok := m[k].(string); ok {
			return clip(v, n)
		}
	}
	return clip(string(raw), n)
}

// text is a tool result's content, which arrives as a string or as
// blocks, cut to n runes.
func text(raw json.RawMessage, n int) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return clip(s, n)
	}
	var blocks []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		var parts []string
		for _, b := range blocks {
			parts = append(parts, b.Text)
		}
		return clip(strings.Join(parts, "\n"), n)
	}
	return clip(string(raw), n)
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + " …"
}

// prompt is the task as the agent reads it.
func prompt(t Task) string {
	var b strings.Builder
	b.WriteString("# The unit\n\n" + t.Goal + "\n\n# Scope — the only files you may change\n\n")
	for _, s := range t.Scope {
		b.WriteString("- " + s + "\n")
	}
	if len(t.Check) > 0 {
		b.WriteString("\n# How to see where you stand\n\nRun `" + strings.Join(t.Check, " ") + "`. It is the estate's own suite; it is not what will judge you.\n")
	}
	if t.Context != "" {
		b.WriteString("\n# What the estate says about the scope\n\n" + t.Context + "\n")
	}
	return b.String()
}

var errNoModel = errors.New("harness: no model configured")
