package flow

import (
	"fmt"
	"testing"
)

// Every unit waits for what it builds on — an earlier unit that writes a
// file it writes or reads — and the last unit for all.
func TestEachUnitWaitsForWhatItBuildsOn(t *testing.T) {
	t.Parallel()
	r := &Run{units: []unit{
		{scope: []string{"a.go"}},
		{scope: []string{"b.go"}},
		{scope: []string{"b.go", "c.go"}},
		{scope: []string{"d.go"}, reads: []string{"a.go"}},
		{scope: []string{"e.go"}},
	}}
	got := r.dependencies()
	want := [][]int{nil, nil, {1}, {0}, {0, 1, 2, 3}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("dependencies %v, want %v", got, want)
	}
}

// A carrying that sends the change back keeps saying so through the
// scheduler: it is not read as a failure, which would stop the run.
func TestASentBackIsNotAFailure(t *testing.T) {
	t.Parallel()
	s := &scheduler{r: &Run{}}
	sb := &sentBack{area: 2, unit: "WU-1", why: "what it relies on is nowhere"}
	if out := s.outcomeOf(finished{err: fmt.Errorf("wrapped: %w", sb)}); out != outSentBack {
		t.Errorf("a carrying sent back was read as outcome %d", out)
	}
}
