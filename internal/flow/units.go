package flow

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

// unit is one work unit as the plan derives it.
type unit struct {
	id, class, aoe string
	title, brief   string
	kind           meta.UnitKind
	// provides is the names it gives the others; uses, the names of
	// theirs it builds on. Together they are the contract.
	provides []meta.Provision
	uses     []string
	// reads is the files of the estate outside its scope it builds on.
	reads           []string
	scope, criteria []string
	preparatoryFor  string
	dependsOn       string
}

// isTests says the unit writes the tests that judge the change.
func (u unit) isTests() bool { return u.kind == meta.TestsUnit }

// isChange says the unit writes the change's new tests and its code
// together, one agent.
func (u unit) isChange() bool { return u.kind == meta.ChangeUnit }

// isContract says the unit declares the contract every other unit builds on.
func (u unit) isContract() bool { return u.kind == meta.ContractUnit }

// names is every name the unit gives the others.
func (u unit) names() []string {
	var out []string
	for _, p := range u.provides {
		if p.Kind != meta.Described && !slices.Contains(out, p.Name) {
			out = append(out, p.Name)
		}
	}
	return out
}

// gives says the unit provides what a use names: a name bare, or a field or
// a method by its type and name — Config.Floor — however its package is
// written before them.
func (u unit) gives(use string) bool {
	return slices.ContainsFunc(u.provides, func(p meta.Provision) bool {
		if p.Kind == meta.Described {
			return false
		}
		if use == p.Name {
			return true
		}
		q := p.Of + "." + p.Name
		return p.Of != "" && (use == q || strings.HasSuffix(use, "."+q))
	})
}

// ambiguous says where a code unit uses a bare name that units give to
// more than one type — Config.Floor and OpenAI.Floor are both Floor — from
// which no order can be read: every such use at once, each to be named with
// its type. A tests unit's uses order nothing: the tests follow the
// contract whatever they call.
func ambiguous(code []unit) string {
	var found []string
	for _, u := range code {
		for _, use := range u.uses {
			if strings.Contains(use, ".") {
				continue
			}
			var as []string
			for _, o := range code {
				for _, p := range o.provides {
					if p.Name == use && p.Kind != meta.Described {
						if q := cmp.Or(p.Of+".", "") + p.Name; !slices.Contains(as, q) {
							as = append(as, q)
						}
					}
				}
			}
			if len(as) > 1 {
				found = append(found, fmt.Sprintf("unit %q uses %s, and the plan gives %s", u.title, use, strings.Join(as, " and ")))
			}
		}
	}
	if len(found) == 0 {
		return ""
	}
	return strings.Join(found, "; ") + " — in each unit's uses, name the one it uses with its type, as Config.Floor"
}

// ticket is one unit as the planner writes it: everything its agent needs,
// and nothing about the other units but what it relies on from them.
type ticket struct {
	Title        string           `json:"title"`
	Kind         string           `json:"kind"`
	Scope        points           `json:"scope"`
	Criteria     points           `json:"criteria"`
	Requirements points           `json:"requirements"`
	Objective    string           `json:"objective"`
	ReliesOn     points           `json:"relies_on"`
	Tasks        points           `json:"tasks"`
	Provides     []meta.Provision `json:"provides"`
	Uses         points           `json:"uses"`
	Reads        points           `json:"reads"`
	Constraints  points           `json:"constraints"`
	EdgeCases    points           `json:"edge_cases"`
	DoneWhen     points           `json:"done_when"`
}

// providedAlready says where a unit provides a name its file declares
// already: provides is what a unit adds; what it changes of what exists is
// its tasks', and a contract that declared it again would break its users.
func (r *Run) providedAlready(u unit) string {
	for _, p := range u.provides {
		if filepath.Ext(p.File) == ".go" {
			// In Go a name is its package's, not its file's: a top-level
			// name once a package, a field or method once a type.
			if at := goTaken(filepath.Join(r.repo, filepath.FromSlash(path.Dir(p.File))), p); at != "" {
				return fmt.Sprintf("it provides %s, which %s declares already in the same package — provides names only what the unit adds, under a name its package does not hold; what it changes of what exists belongs in its tasks", provisionName(p), path.Join(path.Dir(p.File), at))
			}
			continue
		}
		src, err := os.ReadFile(filepath.Join(r.repo, filepath.FromSlash(p.File)))
		if err != nil {
			continue // a file the unit creates
		}
		if names, _ := declaredIn(p.File, src); names[p.Name] {
			return fmt.Sprintf("it provides %s, which %s declares already — provides names only what the unit adds; what it changes of what exists belongs in its tasks", p.Name, p.File)
		}
	}
	return ""
}

// signatures is each provision as its agent reads it: its declaration, and
// where.
func signatures(provides []meta.Provision) []string {
	var out []string
	for _, p := range provides {
		if p.File == "" {
			out = append(out, p.Signature)
			continue
		}
		out = append(out, p.Signature+" — in "+p.File)
	}
	return out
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
	}{{"Relies on", t.ReliesOn}, {"Tasks", t.Tasks}, {"Provides", signatures(t.Provides)}, {"Constraints", t.Constraints},
		{"Edge cases", t.EdgeCases}, {"Done when", t.DoneWhen}} {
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

// unitsOf reads a planner's answer into units, numbered, tests first, and
// holds it to what only the estate as it stands can decide: a file read
// exists or another unit writes it (P11), a name provided is not declared
// already (P7), a name used exists or an earlier unit provides it (P10),
// and a unit fits one agent (P13). What the plan and the specification
// decide alone is meta.PlanBreaches', at breaches.
func (r *Run) unitsOf(p planDraft) ([]unit, string) {
	var tests, code []unit
	for _, pu := range p.Units {
		u := unit{title: pu.Title, class: r.spec.Class, scope: pu.Scope, brief: pu.brief(), kind: meta.UnitKind(pu.Kind),
			uses: pu.Uses, reads: pu.Reads, criteria: pu.Criteria}
		if strings.TrimSpace(pu.Objective) == "" || len(pu.Tasks) == 0 {
			return nil, fmt.Sprintf("unit %q has no objective or no tasks", pu.Title)
		}
		// The plan is what the agents follow, and the planner reads the code
		// before it plans (harness.Study): where the estate shows the plan
		// wrong, it goes back to the planner, told where, to mend — never to
		// the agents with the fault in it. Only a unit's weight is a hint:
		// what does not fit is handed by its outline and read by parts.
		for _, f := range u.reads {
			if fileExists(filepath.Join(r.repo, filepath.FromSlash(f))) {
				continue
			}
			written := slices.ContainsFunc(p.Units, func(o ticket) bool {
				if u.kind == meta.TestsUnit {
					return slices.ContainsFunc(o.Provides, func(pr meta.Provision) bool { return pr.File == f })
				}
				return o.Title != pu.Title && slices.Contains(o.Scope, f)
			})
			if !written {
				return nil, fmt.Sprintf("unit %q reads %s, which neither exists nor is written before it", pu.Title, f)
			}
		}
		if why := r.oversized(u); why != "" {
			r.say(2, "", "a hint: %q %s — its agent is handed outlines where whole files do not fit", pu.Title, why)
		}
		switch u.kind {
		case meta.TestsUnit:
			tests = append(tests, u)
		case meta.CodeUnit:
			u.provides = pu.Provides
			code = append(code, u)
		default:
			return nil, fmt.Sprintf("unit %q is of kind %q, which is neither tests nor code", pu.Title, pu.Kind)
		}
	}
	if r.cfg.Whole && (len(tests) != 1 || len(code) != 1) {
		return nil, fmt.Sprintf("the change is carried whole: one tests unit and one code unit, not %d and %d", len(tests), len(code))
	}
	if problem := r.canonical(tests, code); problem != "" {
		return nil, problem
	}
	if problem := ambiguous(code); problem != "" {
		return nil, problem
	}
	for _, u := range code {
		if why := r.providedAlready(u); why != "" {
			return nil, fmt.Sprintf("unit %q: %s", u.title, why)
		}
	}
	code, problem := orderByUse(code)
	if problem != "" {
		return nil, problem
	}
	if problem := r.undeclarable(code); problem != "" {
		return nil, problem
	}
	if problem := r.orderOf(code); problem != "" {
		return nil, problem
	}
	return r.number(append(tests, code...)), ""
}

// qualifiers is what a name declared in file may be qualified by: its
// package — the folder's name and, in Go, the name its files declare — and,
// in a language whose modules are files, the file's own name.
func (r *Run) qualifiers(file string) []string {
	dir := path.Dir(file)
	q := []string{path.Base(dir), strings.TrimSuffix(path.Base(file), path.Ext(file))}
	if strings.HasSuffix(file, ".go") {
		if pkg, err := goPackageOf(filepath.Join(r.repo, filepath.FromSlash(dir))); err == nil {
			q = append(q, pkg)
		}
	}
	return q
}

// canonical writes every name of the plan as the package it is declared in
// writes it: a name the planner qualified by that package — llm.Step,
// models.Config — is the package's own Step or Config. A field or method
// said to belong to a type of another package is what no unit can add.
func (r *Run) canonical(tests, code []unit) string {
	// What the units provide first: the names the others use are matched
	// against them as their packages write them.
	var provided []meta.Provision
	for i := range code {
		var kept []meta.Provision
		for _, p := range code[i].provides {
			if q, base, ok := cutLast(p.Name, "."); ok && slices.Contains(r.qualifiers(p.File), q) {
				p.Name = base
			}
			// A field or a method named with its type — Config.Floor — is
			// the type's Floor: what its "of" says, or says nothing against.
			if q, base, ok := cutLast(p.Name, "."); ok && (p.Kind == meta.Field || p.Kind == meta.Method) {
				_, short, _ := cutLast(q, ".")
				if p.Of != "" && p.Of != q && p.Of != short && !strings.HasSuffix(q, "."+p.Of) {
					return fmt.Sprintf("unit %q provides %s, a %s of %s, as a %s of %s: say one type", code[i].title, p.Name, p.Kind, q, p.Kind, p.Of)
				}
				p.Name, p.Of = base, cmp.Or(p.Of, q)
			}
			q, base, ok := cutLast(p.Of, ".")
			switch {
			case !ok:
			case slices.Contains(r.qualifiers(p.File), q):
				p.Of = base
			default:
				return fmt.Sprintf("unit %q gives %s to %s, a type of another package than %s's: a unit adds fields and methods only to the types of the package it writes in",
					code[i].title, p.Name, p.Of, p.File)
			}
			kept = append(kept, p)
		}
		code[i].provides = kept
		provided = append(provided, code[i].provides...)
	}
	repo := r.cfg.Estate.Repo(r.repo)
	declaredIn := func(base string) []string {
		var files []string
		for _, p := range provided {
			if p.Name == base {
				files = append(files, p.File)
			}
		}
		if places, err := repo.WhereDefined(base); err == nil {
			for _, pl := range places {
				files = append(files, pl.File)
			}
		}
		return files
	}
	for _, units := range [][]unit{tests, code} {
		for i := range units {
			for j, n := range units[i].uses {
				q, base, ok := cutLast(n, ".")
				if !ok {
					continue
				}
				for _, file := range declaredIn(base) {
					if slices.Contains(r.qualifiers(file), q) {
						units[i].uses[j] = base
						break
					}
				}
			}
		}
	}
	return ""
}

// orderByUse is the code units in an order in which every unit comes after
// those that provide what it uses: of the units free to go next, always the
// one the planner put first. The order is derived, not asked of the
// planner; a circle of uses is the one thing it cannot derive.
func orderByUse(code []unit) ([]unit, string) {
	needs := make([][]int, len(code))
	for i, u := range code {
		for _, name := range u.uses {
			for j, o := range code {
				if j != i && o.gives(name) && !slices.Contains(needs[i], j) {
					needs[i] = append(needs[i], j)
				}
			}
		}
	}
	placed := make([]bool, len(code))
	out := make([]unit, 0, len(code))
	for len(out) < len(code) {
		found := -1
		for i := range code {
			if placed[i] {
				continue
			}
			if !slices.ContainsFunc(needs[i], func(j int) bool { return !placed[j] }) {
				found = i
				break
			}
		}
		if found < 0 {
			// Each unit left waits for another left: say who for whom, by
			// the name it waits on.
			var waits []string
			for i, u := range code {
				if placed[i] {
					continue
				}
				for _, name := range u.uses {
					for j, o := range code {
						if j != i && !placed[j] && o.gives(name) {
							waits = append(waits, fmt.Sprintf("%q uses %s, which %q provides", u.title, name, o.title))
						}
					}
				}
			}
			return nil, "the units wait for one another in a circle — " + strings.Join(waits, "; ") + " — and none can go first: a unit uses only what units before it provide"
		}
		placed[found] = true
		out = append(out, code[found])
	}
	return out, ""
}

// cutLast is s cut around its last sep.
func cutLast(s, sep string) (before, after string, found bool) {
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[:i], s[i+len(sep):], true
	}
	return s, "", false
}

// handedWhole is the files of the estate a unit's agent must be handed
// whole: those it may change, for it edits what it sees. What it reads is
// handed whole where it fits beside them, by its outline where not, and
// does not decide whether a unit fits; the code tests exercise is handed
// them by its declarations.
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
	total := estate.Tokens(u.brief) + estate.Tokens(specDecisions(r.dir, u.isTests()))
	for _, f := range files {
		total += r.weight(f)
	}
	if total <= r.cfg.packBudget() || len(files) <= 1 {
		return ""
	}
	return fmt.Sprintf("would be handed %d tokens — its brief, the specification's decisions and %s, the files it changes, whole — more than the %d one agent is handed; divide it, so that each unit changes fewer files",
		total, strings.Join(r.weighed(files), ", "), r.cfg.packBudget())
}

// orderOf says where a code unit uses a name it cannot build on: one a
// unit after it provides, or one no unit provides and the estate does not
// define.
func (r *Run) orderOf(code []unit) string {
	repo := r.cfg.Estate.Repo(r.repo)
	for _, u := range code {
		for _, name := range u.uses {
			// Code units are in the order of their uses already (orderByUse):
			// what is left to say is a name nothing provides.
			if slices.ContainsFunc(code, func(o unit) bool { return o.gives(name) }) {
				continue
			}
			if places, err := repo.WhereDefined(name); err == nil && len(places) == 0 {
				return fmt.Sprintf("unit %q uses %s, which no unit provides and the estate does not define — a unit provides it first, or the unit does without it", u.title, name)
			}
		}
	}
	return ""
}

// number gives units their ids and their order: every tests unit prepares
// the first code unit, and each code unit depends on the unit before it.
func (r *Run) number(units []unit) []unit {
	for i := range units {
		units[i].id = r.id("WU", i+1)
	}
	firstCode := slices.IndexFunc(units, func(u unit) bool { return !u.isTests() && !u.isContract() })
	var testIDs []string
	for i := range units {
		switch {
		case units[i].isContract():
		case units[i].isTests():
			if firstCode >= 0 { // a plan with no code is sent back (P1), not numbered wrong
				units[i].preparatoryFor = units[firstCode].id
			}
			testIDs = append(testIDs, units[i].id)
		}
	}
	return units
}

// withContract puts first, where the tests and the code are written apart
// and the code provides names, a unit that declares every one of them
// without behaviour, each in the file it is provided in. The tests are written against that interface
// and the code units fill it in, apart and at once where they can: none
// guesses what another will declare.
func (r *Run) withContract(units []unit) []unit {
	var code, tests []unit
	for _, u := range units {
		switch u.kind {
		case meta.ContractUnit:
			return units // already there
		case meta.TestsUnit:
			tests = append(tests, u)
		default:
			code = append(code, u)
		}
	}
	if len(code) == 0 || len(tests) == 0 {
		return units // nothing is written apart that must agree
	}
	var scope []string
	var provides []meta.Provision
	var b strings.Builder
	for _, u := range code {
		for _, p := range u.provides {
			if p.Kind == meta.Described {
				continue
			}
			if !slices.Contains(scope, p.File) {
				scope = append(scope, p.File)
			}
			provides = append(provides, p)
			b.WriteString("- " + p.Signature + " — in " + p.File + ", for " + u.title + "\n")
		}
	}
	if len(provides) == 0 {
		return units
	}
	// What the contract is judged by is what the estate's own suite judges:
	// that, declared, nothing else moves. The new tests judge behaviour,
	// which the contract has none of.
	byTests := map[string]bool{}
	for _, u := range tests {
		for _, c := range u.criteria {
			byTests[c] = true
		}
	}
	var criteria []string
	for _, u := range code {
		for _, c := range u.criteria {
			if !byTests[c] && !slices.Contains(criteria, c) {
				criteria = append(criteria, c)
			}
		}
	}
	if len(criteria) == 0 {
		criteria = code[len(code)-1].criteria
	}
	contract := unit{kind: meta.ContractUnit, criteria: criteria, class: r.spec.Class, scope: scope, provides: provides,
		title: "the contract — every name the units give each other, declared without behaviour",
		brief: "Declare exactly these names, each in the file given, as the estate's language declares them, and nothing else:\n\n" + b.String() +
			"\nNo behaviour: a function or method returns its zero values, or fails as not yet done, in the way the language does; a type has its fields; a constant or variable its declared type. " +
			"Keep what each file already holds working, and the estate building. The tests and the code units are written after you, against exactly what you declare.\n"}
	return r.number(append(append([]unit{contract}, tests...), code...))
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
		kind := "code"
		if u.isTests() {
			kind = "tests"
		}
		fmt.Fprintf(&b, "\n## %s — %s (%s)\nScope: %s\nCriteria: %s\n\n%s", u.id, u.title, kind, strings.Join(u.scope, ", "), joinIDs(u.criteria), u.brief)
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

// provisionName is a provision's name as its package knows it: a field or
// method by its type.
func provisionName(p meta.Provision) string {
	if p.Of != "" {
		return bareType(p.Of) + "." + p.Name
	}
	return p.Name
}

// bareType is a type named by its package or as a pointer, as its own
// package names it.
func bareType(of string) string {
	of = strings.TrimLeft(strings.TrimSpace(of), "*")
	if _, base, ok := cutLast(of, "."); ok {
		return base
	}
	return of
}

// goTaken is the file of the Go package in dir that already holds the name
// p would declare — a top-level name, or a field or method of its type —
// or "" where none does.
func goTaken(dir string, p meta.Provision) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	of := bareType(p.Of)
	member := (p.Kind == meta.Method || p.Kind == meta.Field) && of != ""
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, n), nil, parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && !member && d.Name.Name == p.Name {
					return n
				}
				if d.Recv != nil && member && d.Name.Name == p.Name && len(d.Recv.List) == 1 && receiverType(d.Recv.List[0].Type) == of {
					return n
				}
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					switch sp := sp.(type) {
					case *ast.TypeSpec:
						if !member && sp.Name.Name == p.Name {
							return n
						}
						if st, ok := sp.Type.(*ast.StructType); ok && member && sp.Name.Name == of {
							for _, fd := range st.Fields.List {
								for _, id := range fd.Names {
									if id.Name == p.Name {
										return n
									}
								}
							}
						}
					case *ast.ValueSpec:
						for _, id := range sp.Names {
							if !member && id.Name == p.Name {
								return n
							}
						}
					}
				}
			}
		}
	}
	return ""
}

// receiverType is the name of the type a method's receiver is of.
func receiverType(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return receiverType(t.X)
	case *ast.IndexExpr:
		return receiverType(t.X)
	case *ast.IndexListExpr:
		return receiverType(t.X)
	case *ast.Ident:
		return t.Name
	}
	return ""
}

// criterionIDs is the specification's criteria, by id.
func (r *Run) criterionIDs() []string {
	ids := make([]string, len(r.spec.Criteria))
	for i := range r.spec.Criteria {
		ids[i] = r.id("CR", i+1)
	}
	return ids
}
