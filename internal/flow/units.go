package flow

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

// unit is one work unit as the plan derives it: one agent writes its tests
// and its code.
type unit struct {
	id, class, aoe string
	title, brief   string
	// reads is the files of the estate outside its scope it builds on.
	reads           []string
	scope, criteria []string
	dependsOn       string
}

// buildsOn says the unit builds on what an earlier one leaves: it writes a
// file the other writes, or reads one.
func (u unit) buildsOn(earlier unit) bool {
	return slices.ContainsFunc(u.scope, func(f string) bool { return slices.Contains(earlier.scope, f) }) ||
		slices.ContainsFunc(u.reads, func(f string) bool { return slices.Contains(earlier.scope, f) })
}

// ticket is a unit as the planner writes it.
type ticket struct {
	Title        string `json:"title"`
	Scope        points `json:"scope"`
	Criteria     points `json:"criteria"`
	Requirements points `json:"requirements"`
	Objective    string `json:"objective"`
	ReliesOn     points `json:"relies_on"`
	Tasks        points `json:"tasks"`
	Reads        points `json:"reads"`
	Constraints  points `json:"constraints"`
	EdgeCases    points `json:"edge_cases"`
	DoneWhen     points `json:"done_when"`
}

// brief is the ticket as its agent reads it.
func (t ticket) brief() string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(t.Objective) + "\n")
	if len(t.Requirements) > 0 || len(t.Criteria) > 0 {
		b.WriteString("\nServes: " + strings.Join(append(slices.Clone(t.Requirements), t.Criteria...), ", ") + "\n")
	}
	for _, sec := range []struct {
		title  string
		points []string
	}{{"Relies on", t.ReliesOn}, {"Tasks", t.Tasks}, {"Constraints", t.Constraints}, {"Edge cases", t.EdgeCases}, {"Done when", t.DoneWhen}} {
		if len(sec.points) == 0 {
			continue
		}
		b.WriteString("\n" + sec.title + ":\n")
		for i, p := range sec.points {
			if sec.title == "Tasks" {
				fmt.Fprintf(&b, "%d. %s\n", i+1, strings.TrimSpace(p))
			} else {
				b.WriteString("- " + strings.TrimSpace(p) + "\n")
			}
		}
	}
	return b.String()
}

// unitsOf reads a planner's answer into units, numbered in its order, and
// holds it to what only the estate as it stands can decide: a file read
// exists or an earlier unit writes it (P11). What the plan and the
// specification decide alone is meta.PlanBreaches', at breaches.
func (r *Run) unitsOf(p planDraft) ([]unit, string) {
	var units []unit
	for k, pu := range p.Units {
		u := unit{title: pu.Title, class: r.spec.Class, scope: pu.Scope, brief: pu.brief(), reads: pu.Reads, criteria: pu.Criteria}
		if strings.TrimSpace(pu.Objective) == "" || len(pu.Tasks) == 0 {
			return nil, fmt.Sprintf("unit %q has no objective or no tasks", pu.Title)
		}
		// The plan is what the agents follow, and the planner reads the code
		// before it plans (harness.Study): where the estate shows the plan
		// wrong, it goes back to the planner, told where, to mend — never to
		// the agents with the fault in it. Only a unit's weight is a hint:
		// what does not fit is handed by its outline and read by parts.
		for _, f := range u.reads {
			written := slices.ContainsFunc(p.Units[:k], func(o ticket) bool { return slices.Contains(o.Scope, f) })
			if !written && !fileExists(filepath.Join(r.repo, filepath.FromSlash(f))) {
				return nil, fmt.Sprintf("unit %q reads %s, which neither exists nor is written before it", pu.Title, f)
			}
		}
		if why := r.oversized(u); why != "" {
			r.say(2, "", "a hint: %q %s — its agent is handed outlines where whole files do not fit", pu.Title, why)
		}
		units = append(units, u)
	}
	if r.cfg.Whole && len(units) != 1 {
		return nil, fmt.Sprintf("the change is carried whole: one unit, not %d", len(units))
	}
	return r.number(units), ""
}

// handedWhole is the files of the estate a unit's agent must be handed
// whole: those it may change, for it edits what it sees. What it reads is
// handed whole where it fits beside them, by its outline where not, and
// does not decide whether a unit fits.
func (r *Run) handedWhole(u unit) []string {
	files := slices.Clone(u.scope)
	slices.Sort(files)
	return slices.Compact(files)
}

// weight is what a file of the estate weighs as an agent reads it, in
// tokens; a file not yet written weighs nothing.
func (r *Run) weight(rel string) int {
	b, err := os.ReadFile(filepath.Join(r.repo, filepath.FromSlash(rel)))
	if err != nil {
		return 0
	}
	return estate.Tokens(string(b))
}

// weighed is files, each with its weight.
func (r *Run) weighed(files []string) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = fmt.Sprintf("%s (%d tokens)", f, r.weight(f))
	}
	return out
}

// oversized says why a unit does not fit what one agent is handed — its
// brief, the specification's decisions and its files whole — or nothing.
// A unit of one file that alone does not fit is let be: no plan can divide
// it, and its agent is handed its outline, to read by parts.
func (r *Run) oversized(u unit) string {
	files := r.handedWhole(u)
	total := estate.Tokens(u.brief) + estate.Tokens(specDecisions(r.dir))
	for _, f := range files {
		total += r.weight(f)
	}
	if total <= r.cfg.packBudget() || len(files) <= 1 {
		return ""
	}
	return fmt.Sprintf("would be handed %d tokens — its brief, the specification's decisions and %s, the files it changes, whole — more than the %d one agent is handed; divide it, so that each unit changes fewer files",
		total, strings.Join(r.weighed(files), ", "), r.cfg.packBudget())
}

// number gives units their ids, in the plan's order.
func (r *Run) number(units []unit) []unit {
	for i := range units {
		units[i].id = r.id("WU", i+1)
	}
	return units
}

// planText is a plan as a reviewer reads it: the approach, then every unit
// with its scope and brief.
func planText(units []unit, approach []artifact.Part) string {
	var b strings.Builder
	for _, p := range approach {
		if p.Text != "" {
			b.WriteString(p.Title + ": " + p.Text + "\n")
		}
		for _, pt := range p.Points {
			b.WriteString(p.Title + ": " + pt + "\n")
		}
	}
	for _, u := range units {
		fmt.Fprintf(&b, "\n## %s — %s\nScope: %s\nCriteria: %s\n\n%s", u.id, u.title, strings.Join(u.scope, ", "), joinIDs(u.criteria), u.brief)
	}
	return b.String()
}

// splitIDs is a list of identifiers written "A, B".
func splitIDs(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// signatures is what exists where the change works, for the planner and its
// reviewer: the scope's directories and the new tests', every definition by
// its first line.
func (r *Run) signatures() string {
	paths := append(slices.Clone(r.spec.Scope), r.spec.NewTests...)
	return r.cfg.Estate.Repo(r.repo).Outlined(paths, r.cfg.packBudget()/2)
}

// criterionIDs is the specification's criteria, by id.
func (r *Run) criterionIDs() []string {
	ids := make([]string, len(r.spec.Criteria))
	for i := range r.spec.Criteria {
		ids[i] = r.id("CR", i+1)
	}
	return ids
}

// planUnit is a unit as the plan's record in the data model keeps it.
func planUnit(u unit) meta.WorkUnit {
	return meta.WorkUnit{ID: u.id, Phase: 1, Class: meta.Class(u.class), Scope: u.scope, AreaOfEffect: u.aoe, Criteria: u.criteria,
		DependsOn: splitIDs(u.dependsOn), Title: u.title, Brief: u.brief, Reads: u.reads}
}
