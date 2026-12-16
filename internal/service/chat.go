package service

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/igannytskyi/iflow/internal/agent/chat"
	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/service/protocol"
	"github.com/igannytskyi/iflow/internal/tuning"
	"github.com/igannytskyi/iflow/internal/worktree"
)

// talk is the conversations the service holds, each about a task or a
// project, and the screens watching each.
type talk struct {
	mu       sync.Mutex
	threads  map[string]*chat.Thread
	watchers map[string]map[*protocol.Conn]bool
	// explaining is the tasks whose stop is being explained now, by folder;
	// briefing, those whose question is being summed up now.
	explaining, briefing map[string]bool
	// bounds is what a conversation is held to now: the person's tuning.
	bounds func() tuning.Set
	// worktrees is where changes' worktrees are kept; "" where they are not.
	worktrees string
	// acts is what the person may have done to the task in a folder now.
	acts func(dir string) []string
}

// key is where a conversation is kept: the task's folder, or the project's
// changes folder.
func key(r protocol.ChatRef) string {
	if r.Dir != "" {
		return r.Dir
	}
	return filepath.Join(r.Project, "changes")
}

// thread is the conversation r names, read from disk the first time.
func (t *talk) thread(r protocol.ChatRef) *chat.Thread {
	t.mu.Lock()
	defer t.mu.Unlock()
	k := key(r)
	if th, ok := t.threads[k]; ok {
		return th
	}
	about := func() string { return chat.AboutProject(r.Project, taskLines(r.Project), t.bounds().Chat) }
	if r.Dir != "" {
		about = func() string { return chat.AboutTask(r.Dir, t.bounds().Chat) }
	}
	th := chat.Open(filepath.Join(k, chat.File), about)
	th.Ground, th.Bounds = func() chat.Ground { return t.ground(r) }, t.bounds
	if r.Dir != "" && t.acts != nil {
		th.Acts = func() []string { return t.acts(r.Dir) }
	}
	if t.threads == nil {
		t.threads, t.watchers = map[string]*chat.Thread{}, map[string]map[*protocol.Conn]bool{}
	}
	t.threads[k] = th
	return th
}

// tree is the worktree the change in r is written in, where there is one
// and it holds this carrying of it: before its execution, or sent back to
// its plan, the change has no candidates, and what a worktree holds is an
// earlier carrying's.
func (t *talk) tree(r protocol.ChatRef) (worktree.Tree, bool) {
	if r.Dir == "" || t.worktrees == "" {
		return worktree.Tree{}, false
	}
	if _, err := os.Stat(filepath.Join(r.Dir, artifact.CandidatesDir)); err != nil {
		return worktree.Tree{}, false
	}
	w := worktree.Of(t.worktrees, filepath.Dir(filepath.Dir(r.Dir)), filepath.Base(r.Dir))
	return w, w.Exists()
}

// ground is what the model of r's conversation may read: the project; and
// for a change written in a worktree, that worktree, so that it reads the
// change itself, with the project and the task's documents beside it.
func (t *talk) ground(r protocol.ChatRef) chat.Ground {
	w, ok := t.tree(r)
	if !ok {
		return chat.Ground{Dir: r.Project}
	}
	return chat.Ground{Dir: w.Dir, Beside: []string{r.Project, r.Dir},
		Note: "The repository you read is the one the task is written in: the project with the task's change in it, as its agents left it. " +
			"The project as it stands without the change is read by absolute paths under " + r.Project + ", and the task's own documents, reviews and evidence under " + r.Dir + "."}
}

// state is a conversation as it stands.
func state(r protocol.ChatRef, th *chat.Thread) protocol.ChatState {
	s := protocol.ChatState{ChatRef: r, Partial: th.Partial(), Waiting: th.Waiting(), CostUSD: th.Cost(),
		Messages: []protocol.ChatMessage{}}
	for _, m := range th.Messages() {
		if m.Outdated() {
			continue // said again, as such turns are asked for now
		}
		msg := protocol.ChatMessage{At: m.At, Role: m.Role, Text: m.Text, Model: m.Usage.Model, CostUSD: m.Usage.CostUSD, Err: m.Err}
		for _, w := range m.Ways {
			msg.Ways = append(msg.Ways, protocol.Way(w))
		}
		for _, c := range m.Sources {
			msg.Sources = append(msg.Sources, protocol.Source{URL: c.URL, Title: c.Title})
		}
		s.Messages = append(s.Messages, msg)
	}
	return s
}

// told tells every screen watching r how it stands now.
func (t *talk) told(r protocol.ChatRef) {
	th := t.thread(r)
	s := state(r, th)
	t.mu.Lock()
	var conns []*protocol.Conn
	for c := range t.watchers[key(r)] {
		conns = append(conns, c)
	}
	t.mu.Unlock()
	for _, c := range conns {
		if c.Notify(protocol.ChatChanged, s) != nil {
			t.mu.Lock()
			delete(t.watchers[key(r)], c)
			t.mu.Unlock()
		}
	}
}

// watch tells c how r stands, now and on every move.
func (t *talk) watch(r protocol.ChatRef, c *protocol.Conn) {
	t.thread(r)
	t.mu.Lock()
	k := key(r)
	if t.watchers[k] == nil {
		t.watchers[k] = map[*protocol.Conn]bool{}
	}
	t.watchers[k][c] = true
	t.mu.Unlock()
	t.told(r)
}

// ask puts text to the model in the conversation r, telling who watches as
// the answer is written.
func (s *Service) ask(p protocol.AskParams) error {
	if s.model == nil {
		return &protocol.Error{Code: protocol.Refused, Message: "no model is configured to talk with"}
	}
	m := s.model()
	if m == nil {
		return &protocol.Error{Code: protocol.Refused, Message: "no model is configured to talk with"}
	}
	th := s.talk.thread(p.ChatRef)
	if err := th.Ask(s.ctx, m, p.Text, func() { s.talk.told(p.ChatRef) }); err != nil {
		return fmt.Errorf("the model could not be asked: %w", err)
	}
	s.talk.told(p.ChatRef)
	return nil
}

// explain writes into the conversation of the task v why it could not go
// on, when it failed: not when it landed, held already, or was stopped.
func (s *Service) explain(v flow.View, err error, stopped bool) {
	var areas [7]protocol.Status
	for i, a := range v.Areas {
		areas[i] = protocol.Status(a)
	}
	if v.Dir == "" || s.model == nil || outcomeOf(areas, err, stopped) != protocol.EndFailed {
		return
	}
	r := protocol.ChatRef{Project: v.Repo, Dir: v.Dir}
	stop, ok := chat.StopOf(v.Dir)
	stop = s.made(r, stop)
	m := s.model()
	if !ok || m == nil {
		return
	}
	// How long the model is given to say why a task could not go on: a run
	// is not shown ended until it has.
	ctx, cancel := context.WithTimeout(s.ctx, s.talk.bounds().Filled().Chat.Explain.D())
	defer cancel()
	if s.talk.thread(r).Explain(ctx, m, stop) == nil {
		s.talk.told(r)
	}
}

// taskLines is the project's tasks as they stand, a line each, for the
// model to be handed in a conversation about the project.
func taskLines(project string) []string {
	var out []string
	for _, p := range Catalogue([]string{project}) {
		for _, c := range p.Changes {
			out = append(out, fmt.Sprintf("- %s — %s", c.Name, c.State))
		}
	}
	return out
}

// explainStopped has the model say, in the conversation of the task r
// names, why it stopped and what is the person's to decide, when a screen
// opens it and nothing has said so: the task stopped before a service
// explained it, or without one. A task being carried says it itself when
// it ends.
func (s *Service) explainStopped(r protocol.ChatRef) {
	if r.Dir == "" || s.model == nil || artifact.Running(r.Dir) || s.carries(r.Dir) {
		return
	}
	stop, ok := chat.StopOf(r.Dir)
	stop = s.made(r, stop)
	th := s.talk.thread(r)
	if !ok || th.Explained(stop.N) || th.Waiting() {
		return
	}
	s.talk.mu.Lock()
	if s.talk.explaining == nil {
		s.talk.explaining = map[string]bool{}
	}
	if s.talk.explaining[r.Dir] {
		s.talk.mu.Unlock()
		return
	}
	s.talk.explaining[r.Dir] = true
	s.talk.mu.Unlock()
	defer func() {
		s.talk.mu.Lock()
		delete(s.talk.explaining, r.Dir)
		s.talk.mu.Unlock()
	}()
	m := s.model()
	if m == nil {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, s.talk.bounds().Filled().Chat.Explain.D())
	defer cancel()
	if th.Explain(ctx, m, stop) == nil {
		s.talk.told(r)
	}
}

// made is stop with what the task r names made, its change as a diff
// within the chat's bound; what it spent, in all and by area, which the
// ways' costs are estimated from; and what the checks it stopped on said:
// what its model reads to find out what happened.
func (s *Service) made(r protocol.ChatRef, stop chat.Stop) chat.Stop {
	dir := r.Dir
	// A unit that failed keeps no candidate: what it wrote is in the
	// change's worktree alone.
	made := ""
	if w, ok := s.talk.tree(r); ok {
		made, _ = w.Diff(s.ctx)
	}
	if made == "" {
		if diffs, err := ChangeDiff(dir); err == nil {
			var b strings.Builder
			for _, d := range diffs {
				b.WriteString(d.Unified)
			}
			made = b.String()
		}
	}
	stop.Made = clipRunes(made, s.talk.bounds().Filled().Chat.Made)
	stop.Spent, stop.Spending = spending(dir)
	stop.Checks = clipTail(artifact.Checks(dir), s.talk.bounds().Filled().Chat.Made)
	return stop
}

// spending is what the task in dir has spent, in dollars, in all and by
// area, a line each, as its costs are kept.
func spending(dir string) (spent float64, byArea string) {
	costs, err := artifact.Costs(dir)
	if err != nil {
		return 0, ""
	}
	by, runs := make([]float64, len(artifact.Stages)), make([]int, len(artifact.Stages))
	for _, k := range costs {
		spent += k.CostUSD
		if k.Area > 0 && k.Area < len(by) {
			by[k.Area] += k.CostUSD
			runs[k.Area]++
		}
	}
	var b strings.Builder
	for n := 1; n < len(by); n++ {
		if runs[n] > 0 {
			fmt.Fprintf(&b, "%s: $%.2f over %d piece(s) of work\n", artifact.Stages[n].Name(), by[n], runs[n])
		}
	}
	return spent, b.String()
}

// clipTail is text cut to its last n runes, where what failed is said,
// said to be cut where it is.
func clipTail(text string, n int) string {
	if r := []rune(text); len(r) > n {
		return "(cut here) …\n" + string(r[len(r)-n:])
	}
	return text
}

// clipRunes is text cut to n runes, said to be cut where it is.
func clipRunes(text string, n int) string {
	if r := []rune(text); len(r) > n {
		return string(r[:n]) + "\n… (cut here)"
	}
	return text
}

// acts is what the person may have done, from its conversation, to the
// change in dir as it stands: its question answered, or, stopped, carried
// on, again or closed; nothing while it is at work or once it is over.
func (s *Service) acts(dir string) []string {
	s.mu.Lock()
	entries := slices.Collect(maps.Values(s.runs))
	s.mu.Unlock()
	for _, e := range entries {
		e.mu.Lock()
		finished := e.finished
		e.mu.Unlock()
		if finished {
			continue
		}
		if v := e.run.View(); v.Dir == dir {
			if v.Question == "" {
				return nil
			}
			return []string{chat.ActAccept, chat.ActRefuse}
		}
	}
	rec, err := artifact.ReadRecord(dir)
	if err != nil || len(rec) == 0 || rec[len(rec)-1].Stage != "stopped" {
		return nil
	}
	return []string{chat.ActResume, chat.ActFix, chat.ActRespec, chat.ActClose}
}

// carries says whether a run this service carries is at work on the change
// in dir.
func (s *Service) carries(dir string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.runs {
		e.mu.Lock()
		finished := e.finished
		e.mu.Unlock()
		if !finished && e.run.View().Dir == dir {
			return true
		}
	}
	return false
}

// brief has the model say, in the conversation of the task run carries,
// what the person is to confirm, once for each question the task waits on:
// the question alone does not say what to look at.
func (s *Service) brief(run Run) {
	v := run.View()
	if v.Question == "" || v.Dir == "" || s.model == nil {
		return
	}
	rec, _ := artifact.ReadRecord(v.Dir)
	q := chat.Question{Key: fmt.Sprintf("%d %s", len(rec), v.Question), Text: v.Question}
	q.Spent, q.Spending = spending(v.Dir)
	r := protocol.ChatRef{Project: v.Repo, Dir: v.Dir}
	th := s.talk.thread(r)
	if th.Briefed(q.Key) {
		return
	}
	s.talk.mu.Lock()
	if s.talk.briefing == nil {
		s.talk.briefing = map[string]bool{}
	}
	if s.talk.briefing[v.Dir] {
		s.talk.mu.Unlock()
		return
	}
	s.talk.briefing[v.Dir] = true
	s.talk.mu.Unlock()
	defer func() {
		s.talk.mu.Lock()
		delete(s.talk.briefing, v.Dir)
		s.talk.mu.Unlock()
	}()
	m := s.model()
	if m == nil {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, s.talk.bounds().Filled().Chat.Explain.D())
	defer cancel()
	if th.Brief(ctx, m, q) == nil {
		s.talk.told(r)
	}
}
