package ui

import (
	"testing"

	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// A server's repositories are found by any part of their name, whatever
// its case.
func TestRepositoriesAreFoundByWhatIsTyped(t *testing.T) {
	list := []protocol.Repository{{Name: "igannytskyi/PyCert"}, {Name: "igannytskyi/iFlow"}, {Name: "acme/tool"}}
	got := reposMatching(list, " flow")
	if len(got) != 1 || got[0].Name != "igannytskyi/iFlow" {
		t.Errorf("found %v", got)
	}
	if got := reposMatching(list, "IGANNYTSKYI"); len(got) != 2 {
		t.Errorf("found %v", got)
	}
	if got := reposMatching(list, ""); len(got) != 3 {
		t.Errorf("nothing typed found %v", got)
	}
}
