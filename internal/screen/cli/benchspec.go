package cli

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/igannytskyi/iflow/internal/method/artifact"
)

// docStats is what the bench measures of the specification and the plan a
// task was carried with: how large the specification came out, how often
// each document was written and reviewed, what a review found stopping the
// work, and how long each area took — so that one form of the
// specification can be set against another.
type docStats struct {
	// SpecChars and SpecWords are the specification as the person reads
	// it, change.md.
	SpecChars int `json:"spec_chars"`
	SpecWords int `json:"spec_words"`
	// SpecWrites and PlanWrites are how often each was written — the first
	// time, again after a review, and each attempt a check sent back.
	SpecWrites int `json:"spec_writes"`
	PlanWrites int `json:"plan_writes"`
	// SpecMends and PlanMends are the writings after a review: what a
	// review stopped.
	SpecMends int `json:"spec_mends"`
	PlanMends int `json:"plan_mends"`
	// SpecBlocking and PlanBlocking are the findings the reviews called
	// blocking; SpecFindings and PlanFindings every finding.
	SpecBlocking int `json:"spec_blocking"`
	PlanBlocking int `json:"plan_blocking"`
	SpecFindings int `json:"spec_findings"`
	PlanFindings int `json:"plan_findings"`
	// Seconds is the work of each area, 1 to 6, by what its models took.
	Seconds [7]float64 `json:"seconds_by_area"`
}

// docStatsOf is what the change in dir says of its documents.
func docStatsOf(dir string) docStats {
	var s docStats
	if b, err := os.ReadFile(filepath.Join(dir, artifact.ChangeFile)); err == nil {
		s.SpecChars, s.SpecWords = len([]rune(string(b))), len(strings.Fields(string(b)))
	}
	costs, _ := artifact.Costs(dir)
	for _, c := range costs {
		if c.Area >= 1 && c.Area <= 6 {
			s.Seconds[c.Area] += float64(c.ElapsedMS) / 1000
		}
		switch {
		case strings.HasPrefix(c.What, "the specification"):
			s.SpecWrites++
			if strings.Contains(c.What, "after its review") {
				s.SpecMends++
			}
		case strings.HasPrefix(c.What, "the plan"):
			s.PlanWrites++
			if strings.Contains(c.What, "after its review") {
				s.PlanMends++
			}
		}
	}
	reviews, _ := filepath.Glob(filepath.Join(dir, "reviews", "*.md"))
	for _, path := range reviews {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		blocking, findings := 0, 0
		for _, line := range strings.Split(string(b), "\n") {
			for _, sev := range []string{"blocking", "major", "minor"} {
				if strings.HasPrefix(line, "| "+sev+" |") {
					findings++
					if sev == "blocking" {
						blocking++
					}
				}
			}
		}
		if strings.HasPrefix(filepath.Base(path), "plan-") {
			s.PlanBlocking += blocking
			s.PlanFindings += findings
		} else {
			s.SpecBlocking += blocking
			s.SpecFindings += findings
		}
	}
	return s
}
