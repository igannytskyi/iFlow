package ui

import (
	"strings"

	"github.com/igannytskyi/iflow/internal/agent/models"
)

// modelOption is one line of the list a role's dropdown offers: the heading
// it follows ("" for the strongest executor's None and for nothing else), the
// spec it picks ("" for None), and what the line says of it.
type modelOption struct{ Heading, Spec, Label, Price string }

// dropdownHeading names the heading a spec belongs under: OpenRouter where
// its provider prefix is openrouter, Claude Code where it is claude-code, and
// Other where it names neither or has no colon at all.
func dropdownHeading(spec string) string {
	prefix, _, ok := strings.Cut(spec, ":")
	if ok {
		switch prefix {
		case "openrouter":
			return "OpenRouter"
		case "claude-code":
			return "Claude Code"
		}
	}
	return "Other"
}

// modelLabel is what a role's trigger says of the model it holds: the label
// and price of the offered choice it equals, the spec as it stands where it
// is not offered, and None where the role is unset.
func modelLabel(spec string) string {
	if spec == "" {
		return "None"
	}
	for _, c := range models.Catalogue {
		if c.Spec == spec {
			return strings.TrimSpace(c.Label + "  " + models.PriceOf(c.Spec))
		}
	}
	return spec
}

// modelList is what a role's dropdown opens: every offered model exactly once,
// under the heading of its own source, OpenRouter before Claude Code before
// Other; the model set by hand but not offered once under the heading its spec
// names, never a second time where it is also offered; and, in the stronger
// executor's list alone, a single None before any heading.
func modelList(spec string, stronger bool) []modelOption {
	blocks := make(map[string][]modelOption, 3)
	offered := make(map[string]bool, len(models.Catalogue))
	for _, c := range models.Catalogue {
		h := dropdownHeading(c.Spec)
		blocks[h] = append(blocks[h], modelOption{Heading: h, Spec: c.Spec, Label: c.Label, Price: models.PriceOf(c.Spec)})
		offered[c.Spec] = true
	}
	if spec != "" && !offered[spec] {
		h := dropdownHeading(spec)
		blocks[h] = append(blocks[h], modelOption{Heading: h, Spec: spec, Label: spec})
	}
	var out []modelOption
	if stronger {
		out = append(out, modelOption{Label: "None"})
	}
	for _, h := range []string{"OpenRouter", "Claude Code", "Other"} {
		out = append(out, blocks[h]...)
	}
	return out
}

// dropdownDropPicks forgets the items of one role's list, so that what is not
// drawn leaves no control behind.
func (u *UI) dropdownDropPicks(role string) {
	for k := range u.clicks {
		if strings.HasPrefix(k, "model/pick/"+role+"/") {
			delete(u.clicks, k)
		}
	}
}

// dropdownKeepPicks forgets the items of every list but one, or of every list
// where role is "": at most one role's items exist in a frame.
func (u *UI) dropdownKeepPicks(role string) {
	for k := range u.clicks {
		if !strings.HasPrefix(k, "model/pick/") {
			continue
		}
		if role == "" || !strings.HasPrefix(k, "model/pick/"+role+"/") {
			delete(u.clicks, k)
		}
	}
}

// dropdown draws a role's model dropdown: a trigger naming the model the role
// holds, and, where it is the one open list, its options beneath it as
// ordinary column content inside whatever scroll the panel is drawn in.
func (u *UI) dropdown(gtx C, role, spec string, stronger bool, choose func(spec string)) D {
	btn := u.clicks.of("model/open/" + role)
	if u.clicked(gtx, btn) {
		if u.openList == role {
			u.openList = ""
			u.dropdownKeepPicks("")
		} else {
			u.openList = role
			u.dropdownKeepPicks(role)
		}
	}
	trigger := func(gtx C) D {
		return u.pressable(gtx, btn, u.openList == role, 6,
			stretch(box(u.p.Sunken, u.p.Line, 6, 0, inset(6, 10, u.strong(sizeBody, u.p.Text, modelLabel(spec))))))
	}
	if u.openList != role {
		u.dropdownDropPicks(role)
		return trigger(gtx)
	}
	rows := []W{trigger}
	last := ""
	for _, o := range modelList(spec, stronger) {
		if o.Heading != "" && o.Heading != last {
			last = o.Heading
			rows = append(rows, inset(8, 10, u.text(sizeSmall, u.p.Muted, last)))
		}
		key := "model/pick/" + role + "/" + o.Spec
		if o.Spec == "" {
			key = "model/pick/" + role + "/none"
		}
		pick := u.clicks.of(key)
		raised := o.Spec == spec
		label, price := o.Label, o.Price
		if label == "" {
			label = o.Spec
		}
		if u.clicked(gtx, pick) {
			choose(o.Spec)
			u.openList = ""
		}
		rows = append(rows, func(gtx C) D {
			line := row(8, u.text(sizeBody, u.p.Text, label))
			if price != "" {
				line = row(8, u.text(sizeBody, u.p.Text, label), u.text(sizeSmall, u.p.Muted, price))
			}
			return u.pressable(gtx, pick, raised, 4, stretch(inset(5, 10, line)))
		})
	}
	if u.openList != role {
		u.dropdownKeepPicks("")
	}
	return column(2, rows...)(gtx)
}
