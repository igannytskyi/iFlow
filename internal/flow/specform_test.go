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

// Every specification's record excludes the new tests from the code's scope
// and names them as arbiters, so each reviewer is told how that reads: in
// the bench's short run it was all three of the reviews' blocking findings.
func TestASpecificationsReviewerIsToldHowTheRecordReads(t *testing.T) {
	for _, s := range []string{specReviewSystem, specReviewSystemFull} {
		if !strings.Contains(s, recordFrame) || !strings.Contains(recordFrame, "Excluded are the new tests") {
			t.Error("a reviewer is not told that the new tests are excluded from the code's scope")
		}
	}
}

// Every unit's agent, which writes its tests, is told how a test reaches
// the state it judges, in the planner's own words.
func TestAUnitIsToldHowATestReachesItsState(t *testing.T) {
	r := &Run{dir: t.TempDir()}
	if !strings.Contains(r.goal(unit{id: "WU-001-01", title: "shout"}), testSetup) {
		t.Error("a unit is not told how a test reaches its state")
	}
	if !strings.Contains(plannerSystem, testSetup) {
		t.Error("the planner lost the rule")
	}
}

// The author is told what the reviewer checks first of a specification:
// that each requirement and each edge case is judged, and that no threshold
// is broken by an edge case (bench, 12-02: two of three mends of a
// specification were exactly these).
func TestTheAuthorIsToldEveryRequirementIsJudged(t *testing.T) {
	for _, s := range []string{(&Run{}).authorSystem(), (&Run{cfg: Config{FullSpec: true}}).authorSystem()} {
		if !strings.Contains(s, "Every functional requirement, and every edge case that says what happens, is judged by at least one criterion") {
			t.Error("a form's author is not told every requirement is judged")
		}
	}
}
