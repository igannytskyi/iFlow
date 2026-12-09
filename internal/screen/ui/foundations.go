package ui

import (
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/screen/workspace"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// estateFacts is what the estate model says about a project as a whole —
// area 7 and what area 10 has learned into it — as the service read it,
// asked once beside the window; err is why it could not be.
type estateFacts struct {
	protocol.EstateFacts
	err string
}

// readEstate asks the project's service what the estate model says of it.
func (u *UI) readEstate(p *project) *estateFacts {
	svc, err := p.site.service()
	if err != nil {
		return &estateFacts{err: err.Error()}
	}
	f, err := svc.EstateFacts(u.ctx, p.path)
	if err != nil {
		return &estateFacts{err: err.Error()}
	}
	return &estateFacts{EstateFacts: f}
}

// foundation is one of areas 7 to 13 as it stands for a project: a few
// facts, and whether it has anything to show yet.
type foundation struct {
	n     int
	facts [][2]string // value, what it is
	empty string      // said when there is nothing yet
}

// foundationsOf gathers, for areas 7 to 13, what the project's changes and
// its estate say.
func foundationsOf(f artifact.Files, p *project, e *estateFacts) []foundation {
	var crossings, refusals, reviewsDone, reviewFiles, reviewed, unreviewed int
	var met, failed, undecided, passing, checked, repeatable, evidence int
	var handed, fresh, cached, out int
	var spent float64
	people := map[string]bool{}
	for _, c := range p.ws.Changes {
		if c.State == workspace.Checked {
			checked++
			if c.Report.Passed() {
				passing++
			}
		}
		files, _ := artifact.Glob(f, filepath.Join(c.Change.Dir, "reviews", "*.md")) // read once, under memo
		reviewFiles += len(files)
		for _, k := range c.Costs {
			handed += k.Handed
			fresh += k.Input + k.CacheWrite
			cached += k.CacheRead
			out += k.Output
			spent += k.CostUSD
		}
		for _, it := range c.Items {
			switch it.Kind {
			case "Crossing":
				crossings++
				note := strings.ToLower(it.Field("Note"))
				if strings.Contains(note, "refused") {
					refusals++
				}
				if it.Field("Stage") == "review" {
					reviewsDone++
				}
			case "Review":
				if it.Field("Reviewed before admission") == "yes" {
					reviewed++
				} else {
					unreviewed++
				}
				if by := it.Field("By"); by != "" {
					people[by] = true
				}
			case "Verdict":
				switch it.Field("Outcome") {
				case "met":
					met++
				case "failed":
					failed++
				default:
					undecided++
				}
			case "Evidence":
				evidence++
				if it.Field("Repeatable") == "yes" {
					repeatable++
				}
			}
		}
	}
	owed, settled := 0, 0
	if p.led != nil {
		owed, settled = len(p.led.Owed), len(p.led.Settled)
	}
	var out7 foundation
	switch {
	case e == nil:
		out7 = foundation{n: 7, empty: "reading the estate…"}
	case e.err != "":
		out7 = foundation{n: 7, empty: e.err}
	default:
		when := "never"
		if !e.IndexedAt.IsZero() {
			when = e.IndexedAt.Format("2 Jan 15:04")
		}
		out7 = foundation{n: 7, facts: [][2]string{{strconv.Itoa(e.Files), "files read"}, {strconv.Itoa(e.Names), "names defined"},
			{strconv.Itoa(e.Refs), "references between them"}, {strconv.Itoa(len(e.Regions)), "regions"}, {strconv.Itoa(e.Unwatched), "regions no test watches"}, {when, "last read"}}}
	}
	return []foundation{
		out7,
		{n: 8, facts: [][2]string{{strconv.Itoa(crossings), "crossings recorded"}, {strconv.Itoa(len(p.ws.Changes)), "changes with a record"}},
			empty: "nothing recorded yet"},
		{n: 9, facts: [][2]string{{money(spent), "spent"}, {tokens(handed), "tokens handed by the framework"},
			{tokens(fresh), "tokens read fresh"}, {tokens(cached), "read from cache"}, {tokens(out), "tokens written"}}, empty: "nothing spent yet"},
		{n: 10, facts: [][2]string{{strconv.Itoa(e.correctionsOr()), "edges learned from landings"}, {strconv.Itoa(decisionsKept(f, p.path)), "decisions of yours every author is handed"}}},
		{n: 11, facts: [][2]string{{strconv.Itoa(owed), "escalations open"}, {strconv.Itoa(settled), "settled"}, {strconv.Itoa(reviewed), "specifications read before admission"},
			{strconv.Itoa(unreviewed), "admitted unread"}, {strconv.Itoa(refusals), "refusals"}, {strconv.Itoa(reviewFiles), "agent reviews kept"}}},
		{n: 12, facts: [][2]string{{strings.Join(slices.Sorted(maps.Keys(people)), ", "), "who accepted criteria"}, {strconv.Itoa(reviewsDone), "reviews recorded"}}},
		{n: 13, facts: [][2]string{{strconv.Itoa(passing) + " / " + strconv.Itoa(checked), "changes pass the gate"}, {strconv.Itoa(met), "verdicts met"},
			{strconv.Itoa(failed), "failed"}, {strconv.Itoa(undecided), "undecided"}, {strconv.Itoa(repeatable) + " / " + strconv.Itoa(evidence), "evidence repeatable"}}},
	}
}

func (e *estateFacts) correctionsOr() int {
	if e == nil {
		return 0
	}
	return len(e.Corrections)
}

// decisionsKept is how many of the person's decisions the project keeps for
// every later author.
func decisionsKept(f artifact.Files, root string) int {
	b, err := f.ReadFile(filepath.Join(root, "changes", artifact.DecisionsFile))
	if err != nil {
		return 0
	}
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "- ") {
			n++
		}
	}
	return n
}
