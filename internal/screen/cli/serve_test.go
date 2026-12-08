package cli

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// A service elsewhere is described as the server's: its log is read with
// server:log, and a later commit goes there by deploy, not by this
// program's build replacing it.
func TestAServiceElsewhereIsDescribedAsTheServers(t *testing.T) {
	var out strings.Builder
	app := &App{Out: &out}
	app.describeService(protocol.InitializeResult{PID: 7, Build: "abc"}, "wss://iflow.example.dev")
	got := out.String()
	for _, want := range []string{"socket wss://iflow.example.dev", "mise run server:log", "mise run deploy"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is not in:\n%s", want, got)
		}
	}
	for _, not := range []string{"serve.log", "later build", "replaces it"} {
		if strings.Contains(got, not) {
			t.Errorf("%q is in:\n%s", not, got)
		}
	}
}

// The person's runs — the window's, iflow run's, a resumed one's — are
// carried by one agent where the change fits it.
func TestThePersonsRunsAreCarriedByOneAgent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	app, _ := New(io.Discard, io.Discard)
	if cfg, _ := app.FlowConfig(); !cfg.One {
		t.Error("a run of the person's is divided where one agent could carry it")
	}
}

// serviceAnswering is what the service at a local socket tells a screen of
// itself: its build and when that build was written.
func serviceAnswering(build string, at time.Time) protocol.InitializeResult {
	return protocol.InitializeResult{
		Version: protocol.Version,
		Server:  "iflow",
		Build:   build,
		BuiltAt: at,
		PID:     42,
		Since:   at,
	}
}

// whatTheScreenSays is what this screen, built here, says of the service it is
// told of at a local socket.
func whatTheScreenSays(t *testing.T, s protocol.InitializeResult) string {
	t.Helper()
	var out bytes.Buffer
	app, done := New(&out, &bytes.Buffer{})
	defer done()
	app.describeService(s, "/tmp/iflow-later-build.sock")
	return out.String()
}

func TestAServiceOfALaterBuildIsSaidToBeLater(t *testing.T) {
	id, at := service.Build()
	later := at.Add(time.Hour)
	got := whatTheScreenSays(t, serviceAnswering(id+"-later", later))

	for _, want := range []string{"later build", id + "-later", later.Format(time.DateTime), "iflow service restart", id} {
		if !strings.Contains(got, want) {
			t.Errorf("the screen does not say %q of a later service:\n%s", want, got)
		}
	}
}

func TestAServiceOfTheSameBuildIsNotSaidToBeLater(t *testing.T) {
	id, at := service.Build()
	got := whatTheScreenSays(t, serviceAnswering(id, at))
	if strings.Contains(got, "later build") {
		t.Errorf("the screen claims a later build where the service is this build:\n%s", got)
	}
}

func TestAServiceWhoseBuildCannotBeNamedIsNotSaidToBeLater(t *testing.T) {
	_, at := service.Build()
	got := whatTheScreenSays(t, serviceAnswering("", at.Add(time.Hour)))
	if strings.Contains(got, "later build") {
		t.Errorf("the screen claims a later build where the service's build cannot be named:\n%s", got)
	}
}
