package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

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
