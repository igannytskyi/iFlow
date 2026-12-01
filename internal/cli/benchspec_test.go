package cli

import (
	"os"
	"path/filepath"
	"testing"
)

// The bench reads from a change's folder how large its specification came
// out, how often each document was written and mended after its review,
// what the reviews found blocking, and how long each area took.
func TestTheBenchMeasuresTheDocuments(t *testing.T) {
	dir := t.TempDir()
	put := func(rel, s string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("change.md", "# Specification\n\nfive words in it here")
	put("costs.jsonl", `{"area":1,"what":"the specification","elapsed_ms":2000}
{"area":1,"what":"review of the specification, round 1","elapsed_ms":1000}
{"area":1,"what":"the specification after its review","elapsed_ms":3000}
{"area":2,"what":"the plan","elapsed_ms":4000}
{"area":2,"what":"the plan, attempt 2","elapsed_ms":1000}
`)
	put("reviews/specification-1.md", "| Severity | Where |\n|---|---|\n| blocking | FR-1 | x | y |\n| major | Risks | x | y |\n")
	put("reviews/plan-1.md", "| minor | WU-1 | x | y |\n")
	d := docStatsOf(dir)
	if d.SpecWords != 7 || d.SpecWrites != 2 || d.SpecMends != 1 || d.PlanWrites != 2 || d.PlanMends != 0 {
		t.Errorf("the writings read as %+v", d)
	}
	if d.SpecBlocking != 1 || d.SpecFindings != 2 || d.PlanBlocking != 0 || d.PlanFindings != 1 {
		t.Errorf("the reviews read as %+v", d)
	}
	if d.Seconds[1] != 6 || d.Seconds[2] != 5 {
		t.Errorf("the areas took %v", d.Seconds)
	}
}
