package ui

import (
	"fmt"
	"slices"
	"strings"

	"gioui.org/layout"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/agent/models"
)

// settingsView is what the workbench is set to: how it looks, what carries a
// task out, and which projects it remembers.
func (u *UI) settingsView(gtx C) D {
	models.RefreshPrices(u.bounds().Models, u.invalidate) // the prices shown, read again while the settings are open
	section := func(title, note string, ws ...W) W {
		head := []W{u.strong(sizeBody, u.p.Text, title)}
		if note != "" {
			head = append(head, u.text(sizeSmall, u.p.Muted, note))
		}
		return column(8, append([]W{column(2, head...)}, ws...)...)
	}
	body := []W{
		u.strong(sizeTitle, u.p.Text, "Settings"),
		section("Appearance", "", u.segmented(u.choice("theme/light", "Light", !u.dark, func() { u.theme(false) }),
			u.choice("theme/dark", "Dark", u.dark, func() { u.theme(true) }))),
		section("Task list", "Finished tasks — landed, or closed by you — are folded under each project as Done; this shows them always.",
			u.segmented(u.choice("landed/fold", "Folded", !u.settings.ShowLanded, func() { u.settings.ShowLanded = false; u.settings.save() }),
				u.choice("landed/show", "Shown", u.settings.ShowLanded, func() { u.settings.ShowLanded = true; u.settings.save() }))),
		section("Models", "Which model does each piece of work, and how hard it thinks. A change applies to the next task; one running keeps what it started with. Kept in "+models.File()+"; a key is read from the environment or the keychain, never kept there.",
			u.modelFacts()...),
		section("Projects", "Forgetting a project only takes it off this list; nothing in its folder is touched.", u.projectSettings()...),
	}
	if u.settings.path != "" {
		body = append(body, u.label("Kept in "+u.settings.path))
	}
	return u.scroll(gtx, "settings", body)
}

func (u *UI) theme(dark bool) {
	u.setTheme(dark)
	u.settings.Dark = dark
	u.settings.save()
}

// choice is one of a few options, the chosen one raised, as in a
// segmented control.
func (u *UI) choice(key, label string, on bool, pick func()) W {
	return func(gtx C) D {
		btn := u.clicks.of(key)
		if u.clicked(gtx, btn) && !on {
			pick()
		}
		fg := u.p.Muted
		if on {
			fg = u.p.Text
		}
		w := inset(4, 10, u.text(sizeSmall, fg, label))
		if on {
			w = box(u.p.Surface, u.p.Line, 6, 0, w)
		}
		return u.pressable(gtx, btn, false, 6, w)
	}
}

func (u *UI) modelFacts() []W {
	m, err := models.Load()
	if err != nil {
		// The whole Models group is the failure form: no row, no
		// dropdown, nothing pressable.
		return []W{box(u.p.FailSoft, colorNRGBA{}, 6, 10, column(4, u.text(sizeSmall, u.p.Fail, err.Error())))}
	}
	type role struct {
		key, label string
		spec, eff  *string
		stronger   bool
	}
	roles := []role{
		{"author", "Writes the specification", &m.Roles.Author, &m.Effort.Author, false},
		{"reviewer", "Reviews documents", &m.Roles.Reviewer, &m.Effort.Reviewer, false},
		{"planner", "Divides the work", &m.Roles.Planner, &m.Effort.Planner, false},
		{"executor", "Carries out each unit", &m.Roles.Executor, &m.Effort.Executor, false},
		{"stronger", "Takes the last attempt when the executor fails", &m.Roles.Stronger, nil, true},
	}
	var out []W
	for _, r := range roles {
		r := r
		spec := r.spec
		line := row(10,
			u.strong(sizeBody, u.p.Text, r.label),
			func(gtx C) D {
				return u.dropdown(gtx, r.key, *spec, r.stronger, func(chosen string) {
					*spec = chosen
					u.applyModels(m)
				})
			})
		if r.eff == nil {
			out = append(out, line)
			continue
		}
		eff := r.eff
		var efforts []W
		for _, e := range []string{"low", "medium", "high"} {
			e := e
			efforts = append(efforts, u.choice("effort/"+r.key+"/"+e, e, *eff == e, func() {
				*eff = e
				u.applyModels(m)
			}))
		}
		out = append(out, column(6, line, row(8, u.label("Thinks"), u.segmented(efforts...))))
	}
	// The OpenRouter block, after the role rows: which provider of the same
	// model an OpenRouter-served request asks for.
	route := m.RouteOf()
	out = append(out, column(6, u.label("Provider for the same model"), u.segmented(
		u.choice("route/cheapest", "Cheapest", route == llm.Cheapest, func() { u.setRoute(llm.Cheapest) }),
		u.choice("route/fastest", "Fastest", route == llm.Fastest, func() { u.setRoute(llm.Fastest) }),
		u.choice("route/openrouter", "OpenRouter decides", route == models.ByOpenRouter, func() { u.setRoute(models.ByOpenRouter) }))))
	note := ""
	if n := u.modelsNote.Load(); n != nil {
		note = *n
	}
	if c := u.carriedWith.Load(); c != nil {
		out = append(out, u.text(sizeSmall, u.p.Muted, fmt.Sprintf("A change may spend at most %s, all its models together; criteria are accepted by %s.", money(c.BudgetUSD), c.Person)))
		if note == "" {
			note = c.Problems
		}
	}
	if note != "" {
		var lines []W
		for _, l := range strings.Split(note, "\n") {
			lines = append(lines, u.text(sizeSmall, u.p.Fail, l))
		}
		out = append(out, box(u.p.FailSoft, colorNRGBA{}, 6, 10, column(4, lines...)))
	}
	return out
}

// applyModels keeps a new choice of models, and asks the service, which
// makes the next task's configuration from it, what it makes of it.
func (u *UI) applyModels(m models.Config) {
	if err := m.Save(); err != nil {
		u.modelsNote.Store(new(err.Error()))
		return
	}
	u.askChoice()
}

func (u *UI) projectSettings() []W {
	var out []W
	for _, p := range u.projects {
		out = append(out, func(gtx C) D {
			forget := u.clicks.of("forget/" + p.path)
			if u.clicked(gtx, forget) && !p.running() {
				u.forget(p)
			}
			action := func(gtx C) D {
				return u.pressable(gtx, forget, false, 4, inset(4, 10, u.text(sizeSmall, u.p.Fail, "forget")))
			}
			if p.running() {
				action = u.text(sizeSmall, u.p.Faint, "running")
			}
			return layout.Flex{Gap: gtx.Dp(12), Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(width(160, u.strong(sizeBody, u.p.Text, p.name))),
				layout.Flexed(1, u.monoLine(sizeSmall, u.p.Muted, p.path)),
				layout.Rigid(action))
		})
	}
	if len(out) == 0 {
		out = append(out, u.text(sizeBody, u.p.Muted, "none yet"))
	}
	out = append(out, u.text(sizeSmall, u.p.Faint, fmt.Sprintf("%s remembered; add one with + on the left.", plural(len(u.projects), "project"))))
	return out
}

func (u *UI) forget(p *project) {
	if p.kept != nil && u.client != nil {
		// The project is the service's: it forgets it, and the folder stays.
		svc, path := u.client, p.path
		go func() { _ = svc.ForgetProject(u.ctx, path) }()
	}
	u.projects = slices.DeleteFunc(u.projects, func(q *project) bool { return q == p })
	u.settings.Projects = slices.DeleteFunc(u.settings.Projects, func(s string) bool { return s == p.path })
	if u.cur == p {
		u.cur = nil
		if len(u.projects) > 0 {
			u.cur = u.projects[0]
		}
	}
	u.settings.save()
}

// setRoute chooses which provider of the same model OpenRouter serves: it
// loads the choice of models, sets the route on it, and applies it through
// applyModels — saved to models.json at once, and the service asked what
// it makes of it — the same path a model choice takes.
func (u *UI) setRoute(r string) {
	m, err := models.Load()
	if err != nil {
		u.modelsNote.Store(new(err.Error()))
		return
	}
	m.SetRoute(r)
	u.applyModels(m)
}
