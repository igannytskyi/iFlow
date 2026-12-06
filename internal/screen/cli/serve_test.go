package cli

import (
	"io"
	"strings"
	"testing"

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
