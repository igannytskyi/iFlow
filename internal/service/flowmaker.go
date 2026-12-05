package service

import (
	"context"
	"io"
	"path/filepath"

	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// FlowMaker makes runs as the path carries any, with what Config answers:
// asked again for every run, so that a run takes the models chosen when it
// starts. Its second value says what is wrong with the choice of models,
// if anything.
type FlowMaker struct {
	Config func() (flow.Config, string)
}

// New starts a task on a project, with what the start varies of the
// person's settings, for this run alone.
func (m FlowMaker) New(p protocol.StartParams, changed func()) (Run, error) {
	cfg, _ := m.Config()
	var tape io.Closer
	if p.Vary != nil {
		var err error
		if cfg, tape, err = varied(cfg, *p.Vary); err != nil {
			return nil, err
		}
	}
	r := flow.New(cfg, p.Project, p.Statement, changed)
	r.Settles(p.Settles...)
	if tape != nil {
		return closing{r, tape}, nil
	}
	return r, nil
}

// closing is a run whose tape is closed when it ends.
type closing struct {
	*flow.Run
	tape io.Closer
}

func (c closing) Start(ctx context.Context) error {
	defer c.tape.Close()
	return c.Run.Start(ctx)
}

// Resume carries a stopped change on.
func (m FlowMaker) Resume(dir string, settles []string, changed func()) (Run, error) {
	r, err := flow.Resume(m.config(), projectOf(dir), dir, changed)
	if err != nil {
		return nil, err
	}
	r.Settles(settles...)
	return r, nil
}

// Reopen carries a change again from its specification or its plan.
func (m FlowMaker) Reopen(dir string, from int, notes string, settles []string, changed func()) (Run, error) {
	r, err := flow.Reopen(m.config(), projectOf(dir), dir, from, notes, changed)
	if err != nil {
		return nil, err
	}
	r.Settles(settles...)
	return r, nil
}

// Describe writes the whole specification of a change carried before one
// was, with the author the settings choose now.
func (m FlowMaker) Describe(ctx context.Context, dir string) error {
	return flow.Describe(ctx, m.config(), projectOf(dir), dir)
}

// Choice is what a run started now would be carried with.
func (m FlowMaker) Choice() protocol.Choice {
	cfg, problems := m.Config()
	ch := protocol.Choice{BudgetUSD: cfg.BudgetUSD, Person: cfg.Person, Problems: problems, Tuning: cfg.Bounds}
	if cfg.Model != nil {
		ch.Author = cfg.Model.Name()
	}
	return ch
}

func (m FlowMaker) config() flow.Config {
	cfg, _ := m.Config()
	return cfg
}

var _ Maker = FlowMaker{}

// projectOf is the estate a change's folder belongs to: <estate>/changes/<slug>.
func projectOf(dir string) string { return filepath.Dir(filepath.Dir(dir)) }
