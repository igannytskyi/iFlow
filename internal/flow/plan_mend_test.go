package flow

import (
	"context"
	"reflect"
	"testing"

	"github.com/igannytskyi/iflow/internal/agent/llm"
)

// A plan is mended by its units' numbers: a unit named is taken whole, null
// takes one out, the number after the last adds one, and the units not
// named stand; a list is the units whole; a number with no unit is refused.
func TestAPlanIsMendedUnitByUnit(t *testing.T) {
	t.Parallel()
	was := planDraft{Units: tickets{{Title: "tests"}, {Title: "contract"}, {Title: "code", Scope: []string{"a.go"}}}}
	was.Approach.Summary = "three units"
	titles := func(p planDraft) []string {
		var out []string
		for _, u := range p.Units {
			out = append(out, u.Title)
		}
		return out
	}
	p := was.clone()
	if err := llm.JSON(`{"units": {"3": {"title": "code, mended", "scope": ["a.go", "b.go"]}, "2": null, "4": {"title": "docs"}}}`, &p); err != nil {
		t.Fatal(err)
	}
	if got := titles(p); !reflect.DeepEqual(got, []string{"tests", "code, mended", "docs"}) || p.Approach.Summary != "three units" {
		t.Errorf("the mend was not laid unit by unit: %v, %q", got, p.Approach.Summary)
	}
	if !reflect.DeepEqual(titles(was), []string{"tests", "contract", "code"}) {
		t.Errorf("the plan mended over was changed: %v", titles(was))
	}
	whole := was.clone()
	if err := llm.JSON(`{"units": [{"title": "one"}]}`, &whole); err != nil || !reflect.DeepEqual(titles(whole), []string{"one"}) {
		t.Errorf("a list is not the units whole: %v (%v)", titles(whole), err)
	}
	bad := was.clone()
	if err := llm.JSON(`{"units": {"7": {"title": "far"}}}`, &bad); err == nil {
		t.Error("a unit with no number in the plan was mended")
	}
	if n := was.numbered(); n != "1. tests\n2. contract\n3. code\n" {
		t.Errorf("the units are numbered %q", n)
	}
}

type shapedStub struct{ stubModel }

func (shapedStub) AskShaped(context.Context, string, string, string, map[string]any) (string, llm.Usage, error) {
	return "{}", llm.Usage{}, nil
}
