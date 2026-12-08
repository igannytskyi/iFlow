package service

import (
	"context"
	"errors"
	"time"

	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// What the gate finds in a change, and whether the framework's own
// arbiters pass against it, is judged here, so that a screen shows the
// judgement and never makes it.

// check is what the gate finds in the change in dir.
func (s *Service) check(ctx context.Context, dir string) (protocol.Report, error) {
	if s.gate == nil {
		return protocol.Report{}, errors.New("this service has no gate")
	}
	c, err := artifact.Load(dir)
	if err != nil {
		return protocol.Report{}, err
	}
	return reportOf(s.gate.Check(ctx, c)), nil
}

// status is every change under where at a glance.
func (s *Service) status(ctx context.Context, where string) ([]protocol.Standing, error) {
	if s.gate == nil {
		return nil, errors.New("this service has no gate")
	}
	rows, err := s.gate.Status(ctx, where)
	if err != nil {
		return nil, err
	}
	out := make([]protocol.Standing, len(rows))
	for i, r := range rows {
		out[i] = protocol.Standing(r)
	}
	return out, nil
}

// reportOf is what the gate found, as a screen is told it.
func reportOf(r gate.Report) protocol.Report {
	out := protocol.Report{Findings: make([]protocol.Finding, 0, len(r.Findings))}
	for _, f := range r.Findings {
		sev := protocol.Fail
		if f.Severity == gate.Note {
			sev = protocol.Note
		}
		out.Findings = append(out.Findings, protocol.Finding{Rule: f.Rule, Severity: sev, Message: f.Message})
	}
	return out
}

// frameworkState says whether project is the framework the gate judges by,
// and whether its arbiters have passed against it as it is now.
func frameworkState(project string) protocol.FrameworkState {
	home := gate.Home()
	if home == "" || home != project || !gate.IsFramework(project) {
		return protocol.FrameworkState{}
	}
	_, ok := gate.Verified(home)[gate.ArbitersKey(home)]
	return protocol.FrameworkState{Framework: true, Verified: ok}
}

// verify runs the framework's own arbiters against project, which must be
// the framework, as it is now, for as long as within: R22 holds every
// landing until they pass.
func verify(ctx context.Context, project string, within time.Duration) error {
	if !frameworkState(project).Framework {
		return &protocol.Error{Code: protocol.Refused, Message: project + " is not the framework this service judges by"}
	}
	run, err := gate.Arbiters(ctx, project, within)
	switch {
	case err != nil:
		return errors.New("the framework's tests could not be run: " + err.Error())
	case !run.Passed:
		return errors.New("the framework's own tests fail against it as it is now, so R22 holds its landings")
	}
	return nil
}
