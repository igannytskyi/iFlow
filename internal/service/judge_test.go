package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// A screen is told what the gate finds in a change, in the protocol's
// terms, and a service with no gate says it has none rather than that the
// change passes.
func TestTheGatesFindingsAreToldAScreen(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs("../../examples/greeting/changes/greet-the-world")
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{gate: gate.New(estate.NewLocal())}
	rep, err := s.check(context.Background(), dir)
	if err != nil {
		t.Fatalf("check(%q): %v", dir, err)
	}
	for _, f := range rep.Findings {
		if f.Severity != protocol.Fail && f.Severity != protocol.Note {
			t.Errorf("finding %+v has no severity the protocol names", f)
		}
	}
	if _, err := (&Service{}).check(context.Background(), dir); err == nil {
		t.Error("a service with no gate answered a check")
	}
}

// Only the framework the service judges by is the framework; another
// project is told it is not, and asking to verify it is refused.
func TestOnlyTheFrameworkIsVerified(t *testing.T) {
	t.Parallel()
	other := t.TempDir()
	if st := frameworkState(other); st.Framework {
		t.Errorf("frameworkState(%q) = %+v, want no framework", other, st)
	}
	if err := verify(context.Background(), other, time.Minute); err == nil {
		t.Errorf("verify(%q) ran the arbiters of a project that is not the framework", other)
	}
	if home := gate.Home(); home != "" {
		if st := frameworkState(home); !st.Framework {
			t.Errorf("frameworkState(%q) = %+v, want the framework", home, st)
		}
	}
}
