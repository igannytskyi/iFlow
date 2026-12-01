package flow

import (
	"strings"
	"testing"
)

// The author writes the short form unless the run asks for the full one,
// and each form's reviewer is told what that form holds.
func TestTheSpecificationIsShortUnlessAskedFull(t *testing.T) {
	short, full := (&Run{}).authorSystem(), (&Run{cfg: Config{FullSpec: true}}).authorSystem()
	if !strings.Contains(short, "The specification is short") || strings.Contains(short, `"interfaces"`) {
		t.Error("the short form asks for the design")
	}
	if !strings.Contains(full, `"interfaces"`) || !strings.Contains(full, `"success_metrics"`) {
		t.Error("the full form does not ask for every section")
	}
	for _, s := range []string{short, full} {
		if !strings.Contains(s, "Rules you must follow") || !strings.HasPrefix(s, "You state a change") {
			t.Error("a form lost the author's head or rules")
		}
	}
	if !strings.Contains(specReviewSystem, "Never ask for design") || strings.Contains(specReviewSystemFull, "Never ask for design") {
		t.Error("a reviewer was told the other form's measure")
	}
}

// A short specification needs a summary, flows and requirements, and no
// design.
func TestAShortSpecificationNeedsNoDesign(t *testing.T) {
	var d draft
	d.Document.Summary, d.Document.Flows, d.Document.Requirements = "s", []string{"f"}, []string{"FR-1 r"}
	for _, p := range d.problems() {
		if strings.Contains(p, "does not specify") {
			t.Errorf("a short specification was refused for its design: %s", p)
		}
	}
	d.Document.Flows = nil
	found := false
	for _, p := range d.problems() {
		found = found || strings.Contains(p, "does not specify")
	}
	if !found {
		t.Error("a specification with no flows was let stand")
	}
}
