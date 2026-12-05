// Package models is which model does each piece of work: kept in the user's
// configuration directory, chosen in the workbench or by hand, and turned
// into what a run is carried out with.
package models

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/atomicfile"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// Config is which model does each piece of work, kept in the user's
// configuration directory so that the workbench reads it however it was
// started. A key is never kept here: it is read from the environment or,
// on a Mac, from the keychain, where only its owner puts it.
type Config struct {
	Providers map[string]Provider `json:"providers"`
	// Roles name a model for each kind of work as provider:model —
	// "openrouter:z-ai/glm-5.3-flash", "claude-code:sonnet".
	Roles Roles `json:"roles"`
	// Effort is how hard each role's model thinks: low, medium or high.
	Effort Roles `json:"effort"`

	// Route is which provider OpenRouter serves a model from: "cheapest",
	// the default, "fastest", or "openrouter" to leave it to OpenRouter.
	Route string `json:"route,omitempty"`
	// FloorPricing is the switch Route replaced, read from a models.json
	// written before it: true was the cheapest route, false OpenRouter's.
	// It is never written again.
	FloorPricing *bool `json:"floor_pricing,omitempty"`
	// BudgetUSD is what one change may spend, all its models together; 2
	// where it is not set. ReviewRounds is how often a specification and a
	// plan are reviewed; 1 where it is not set. Both are the person's,
	// switched in the window's Settings or the terminal's, read by the
	// service at every change it starts.
	BudgetUSD    float64 `json:"budget_usd,omitempty"`
	ReviewRounds int     `json:"review_rounds,omitempty"`
	// Spec is the form a specification is written in: "short", where it is
	// not set — what changes and how it is judged — or "full", the product
	// requirements, design and request for comments together.
	Spec string `json:"spec,omitempty"`
	// Fallback is the Claude Code model that takes a role whose own model
	// cannot be had — no key, an unknown provider — and the units when
	// IFLOW_EXECUTOR=agent hands them to Claude Code's agent; FallbackModel
	// says it where it is not set.
	Fallback string `json:"fallback,omitempty"`
	// Tuning is every bound the work is held to that the person changed;
	// the rest are their defaults.
	Tuning tuning.Set `json:"tuning,omitzero"`
}

// Roles is one value for each kind of work.
type Roles struct {
	Author   string `json:"author"`
	Reviewer string `json:"reviewer"`
	Planner  string `json:"planner"`
	Executor string `json:"executor"`
	// Stronger takes a unit's last attempt when the executor's failed; none
	// when empty.
	Stronger string `json:"executor_stronger,omitempty"`
}

// Provider is a server speaking the OpenAI chat protocol, and where its key
// is found.
type Provider struct {
	Base string `json:"base"`
	// KeyEnv is the variable holding the key; Keychain the keychain item,
	// by service, read where the variable is not set.
	KeyEnv   string `json:"key_env,omitempty"`
	Keychain string `json:"keychain,omitempty"`
	// Prices, per model, for a server that does not say what an answer
	// cost: a million tokens in, from cache, out.
	Prices map[string]llm.Price `json:"prices,omitempty"`
}

// fileOverride is where SetFile points File(); empty, the default.
var fileOverride string

// SetFile points the choice of models at a path of the caller's choosing —
// the seam the tests read and write models.json through. SetFile("")
// restores the default behaviour, the path in the user's configuration
// directory.
func SetFile(path string) { fileOverride = path }

// ModelsFile is where the choice of models is kept.
func File() string {
	if fileOverride != "" {
		return fileOverride
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "iflow", "models.json")
}

// Default is what a first start writes: the author and the planner on GLM
// 5.3, the rest on GLM 5.3 Flash, through OpenRouter, and DeepSeek beside it
// to compare, both by one key.
func Default() Config {
	return Config{
		Providers: map[string]Provider{
			"openrouter": {Base: "https://openrouter.ai/api/v1", KeyEnv: "OPENROUTER_API_KEY", Keychain: "iflow.openrouter"},
			"deepseek": {Base: "https://api.deepseek.com/v1", KeyEnv: "DEEPSEEK_API_KEY", Keychain: "iflow.deepseek",
				Prices: map[string]llm.Price{"deepseek-chat": {In: 0.30, Cached: 0.03, Out: 1.20}}},
		},
		// The author and the planner decide what every later step builds
		// on, reading the code first: on GLM 5.3, which wrote specifications
		// of real size at once where Flash wrote none usable (bench, 11-23).
		// The units are carried by Flash, with GLM 5.3 as the agent.
		Roles: Roles{Author: "openrouter:z-ai/glm-5.3", Reviewer: "openrouter:z-ai/glm-5.3-flash",
			Planner: "openrouter:z-ai/glm-5.3", Executor: "openrouter:z-ai/glm-5.3-flash", Stronger: "openrouter:z-ai/glm-5.3"},
		Effort: Roles{Author: "medium", Reviewer: "medium", Planner: "medium", Executor: "low"},
		Route:  llm.Cheapest,
	}
}

// FallbackModel is the Claude Code model that takes a role whose own
// model cannot be had: what Fallback says, or Sonnet.
func (m Config) FallbackModel() string { return cmp.Or(m.Fallback, "sonnet") }

// ByOpenRouter is the route that leaves the provider to OpenRouter.
const ByOpenRouter = "openrouter"

// RouteOf is the route the person chose: what Route says, or, in a
// models.json from before it, what the floor switch said; the cheapest
// where neither is written.
func (m Config) RouteOf() string {
	switch {
	case m.Route != "":
		return m.Route
	case m.FloorPricing != nil && !*m.FloorPricing:
		return ByOpenRouter
	}
	return llm.Cheapest
}

// SetRoute chooses the route, and drops the switch it replaced.
func (m *Config) SetRoute(r string) {
	m.Route, m.FloorPricing = r, nil
}

// route is the route as a model is built with it: empty where OpenRouter
// decides.
func (m Config) route() string {
	if r := m.RouteOf(); r != ByOpenRouter {
		return r
	}
	return ""
}

// Load reads the choice of models, writing the default on a first start.
func Load() (Config, error) {
	path := File()
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		m := Default()
		_ = m.Save()
		return m, nil
	}
	if err != nil {
		return Config{}, err
	}
	var m Config
	if err := json.Unmarshal(b, &m); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return m, nil
}

// Model is the model a role names, ready to be asked.
func (m Config) Model(spec, effort string) (llm.Model, error) {
	provider, name, ok := strings.Cut(spec, ":")
	if !ok || name == "" {
		return nil, fmt.Errorf("%q names no model: write it provider:model", spec)
	}
	if provider == "claude-code" {
		return llm.ClaudeCode{Model: name, Effort: effort}, nil
	}
	p, ok := m.Providers[provider]
	if !ok {
		return nil, fmt.Errorf("%q names provider %q, which %s does not describe", spec, provider, File())
	}
	key, err := p.key(m.Tuning.Models.Filled().KeyHeld.D())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", provider, err)
	}
	return llm.OpenAI{BaseURL: p.Base, Key: key, Model: name, Provider: provider, Effort: effort,
		Price: p.Prices[name], Route: m.route(), Bounds: m.Tuning.Models}, nil
}

// key is the provider's key, from the environment or the keychain, where
// one found within held is used again.
func (p Provider) key(held time.Duration) (string, error) {
	if p.KeyEnv != "" {
		if k := strings.TrimSpace(os.Getenv(p.KeyEnv)); k != "" {
			return k, nil
		}
	}
	if p.Keychain != "" {
		if k := fromKeychain(p.Keychain, held); k != "" {
			return k, nil
		}
	}
	return "", fmt.Errorf("no key: set %s, or put it in the keychain as %s", p.KeyEnv, p.Keychain)
}

// heldKey is a key the keychain gave, and when.
type heldKey struct {
	key string
	at  time.Time
}

var keychain sync.Map // service → heldKey

// fromKeychain is the key kept in the keychain under service, or "". A key
// found within held is used without asking again: every role of a run, and
// every run started within it, would otherwise start a process each to ask.
// A key put in the keychain is seen at once, since a key not found is not
// remembered; one replaced there is used from when held runs out.
func fromKeychain(service string, held time.Duration) string {
	if h, ok := keychain.Load(service); ok && time.Since(h.(heldKey).at) < held {
		return h.(heldKey).key
	}
	out, err := exec.Command("security", "find-generic-password", "-s", service, "-w").Output()
	k := strings.TrimSpace(string(out))
	if err != nil || k == "" {
		keychain.Delete(service)
		return ""
	}
	keychain.Store(service, heldKey{k, time.Now()})
	return k
}

// Describe writes which model does what and whether its key is found —
// never the key.
func (m Config) Describe(w io.Writer) {
	fmt.Fprintf(w, "models, from %s\n\n", File())
	for _, r := range []struct{ role, spec, effort string }{
		{"author", m.Roles.Author, m.Effort.Author}, {"reviewer", m.Roles.Reviewer, m.Effort.Reviewer},
		{"planner", m.Roles.Planner, m.Effort.Planner}, {"executor", m.Roles.Executor, m.Effort.Executor},
		{"agent", m.Roles.Stronger, m.Effort.Executor}, // the executor's second rung, where set
	} {
		if r.spec == "" {
			continue
		}
		state := "ready"
		if _, err := m.Model(r.spec, r.effort); err != nil {
			state = err.Error()
		}
		fmt.Fprintf(w, "  %-9s %-36s effort %-7s %s\n", r.role, r.spec, r.effort, state)
	}
}

// Save writes the choice of models where Load reads it.
func (m Config) Save() error {
	path := File()
	if path == "" {
		return errors.New("no configuration directory")
	}
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(path, append(out, '\n'), 0o644)
}

// Choice is a model one can pick for a role; what it costs is PriceOf its
// spec, read from OpenRouter's catalogue.
type Choice struct {
	Spec, Label string
}

// Catalogue is the models offered for picking.
var Catalogue = []Choice{
	{"openrouter:z-ai/glm-5.3-flash", "GLM 5.3 Flash"},
	{"openrouter:z-ai/glm-5.3", "GLM 5.3"},
	{"openrouter:deepseek/deepseek-v4.1-flash", "DeepSeek V4.1 Flash"},
	{"openrouter:amazon/ergo-1.0", "Amazon Ergo 1.0"},
	{"claude-code:haiku", "Claude Haiku"},
	{"claude-code:sonnet", "Claude Sonnet"},
}

// Try asks each model named a one-word question, once, and says what the
// answer cost — the proof that a key works, at the price of a few tokens.
func (m Config) Try(ctx context.Context, w io.Writer) int {
	fmt.Fprintln(w)
	seen := map[string]bool{}
	failed := false
	for _, spec := range []string{m.Roles.Author, m.Roles.Reviewer, m.Roles.Planner, m.Roles.Executor, m.Roles.Stronger} {
		if spec == "" || seen[spec] {
			continue
		}
		seen[spec] = true
		md, err := m.Model(spec, "low")
		if err != nil {
			fmt.Fprintf(w, "  %-36s %v\n", spec, err)
			failed = true
			continue
		}
		began := time.Now()
		answer, u, err := md.Ask(ctx, "Answer with one word.", "Say OK.")
		if err != nil {
			fmt.Fprintf(w, "  %-36s %v\n", spec, err)
			failed = true
			continue
		}
		fmt.Fprintf(w, "  %-36s answered %q in %s: %d tokens in, %d from cache, %d out, $%.6f\n",
			spec, strings.TrimSpace(answer), time.Since(began).Round(time.Millisecond), u.Input, u.CacheRead, u.Output, u.CostUSD)
	}
	if failed {
		return 1
	}
	return 0
}
