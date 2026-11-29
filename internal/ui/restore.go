package ui

import (
	"encoding/json"
	"slices"

	"gioui.org/layout"
)

// The tabs and each task's panes are kept between sessions, as a terminal
// of sessions restores its tabs and panes: the window opens on the tasks it
// had open, divided as they were. A run the window held is not kept by its
// key — the run is the service's, and found again there — only tasks known
// by their change's folder.

// savedTab is a tab as kept: the project's folder and the task's key.
type savedTab struct {
	Path string `json:"path"`
	Key  string `json:"key"`
}

// savedTile is a tile as kept: a pane's kind and unit, or a division and
// the two tiles it divides.
type savedTile struct {
	Kind  paneKind   `json:"kind,omitempty"`
	Unit  string     `json:"unit,omitempty"`
	Axis  string     `json:"axis,omitempty"` // "right" or "down"
	Ratio float32    `json:"ratio,omitempty"`
	A     *savedTile `json:"a,omitempty"`
	B     *savedTile `json:"b,omitempty"`
}

func (t *tile) saved() *savedTile {
	if t.pane != nil {
		return &savedTile{Kind: t.pane.kind, Unit: t.pane.unit}
	}
	axis := "right"
	if t.axis == layout.Vertical {
		axis = "down"
	}
	return &savedTile{Axis: axis, Ratio: t.ratio, A: t.a.saved(), B: t.b.saved()}
}

// restored is the panes a kept tile stands for, or nil where it holds
// something no pane shows.
func restored(st *savedTile) *panes {
	ps := &panes{}
	var build func(st *savedTile) *tile
	build = func(st *savedTile) *tile {
		switch {
		case st == nil:
			return nil
		case st.A == nil && st.B == nil:
			if !slices.Contains(paneKinds, st.Kind) {
				return nil
			}
			t := ps.leaf(st.Kind)
			t.pane.unit = st.Unit
			return t
		}
		a, b := build(st.A), build(st.B)
		if a == nil || b == nil {
			return nil
		}
		axis := layout.Horizontal
		if st.Axis == "down" {
			axis = layout.Vertical
		}
		return &tile{axis: axis, ratio: min(max(st.Ratio, 0.15), 0.85), a: a, b: b}
	}
	if ps.root = build(st); ps.root == nil {
		return nil
	}
	return ps
}

// paneLayoutKey is what a task's panes are kept under.
func paneLayoutKey(path, key string) string { return path + "|" + key }

// keepLayout writes the tabs and the panes of the tasks open to the
// settings, where they differ from what is kept.
func (u *UI) keepLayout() {
	var tabs []savedTab
	layouts := map[string]*savedTile{}
	for _, t := range u.tabs {
		if t.key == runKey {
			continue
		}
		tabs = append(tabs, savedTab{t.path, t.key})
		if p := u.projectOf(t.path); p != nil {
			if ps, ok := p.panes[t.key]; ok && !ps.auto { // panes that follow the stage are laid again
				layouts[paneLayoutKey(t.path, t.key)] = ps.root.saved()
			}
		}
	}
	was, _ := json.Marshal([]any{u.settings.Tabs, u.settings.Panes})
	now, _ := json.Marshal([]any{tabs, layouts})
	if string(was) == string(now) {
		return
	}
	u.settings.Tabs, u.settings.Panes = tabs, layouts
	u.settings.save()
}

// restoreTabs opens the tabs kept, of the projects there are.
func (u *UI) restoreTabs() {
	for _, t := range u.settings.Tabs {
		if u.projectOf(t.Path) != nil && !slices.Contains(u.tabs, tab{t.Path, t.Key}) {
			u.tabs = append(u.tabs, tab{t.Path, t.Key})
		}
	}
}

// keptPanes is the panes kept for a task, or nil.
func (u *UI) keptPanes(path, key string) *panes {
	st, ok := u.settings.Panes[paneLayoutKey(path, key)]
	if !ok {
		return nil
	}
	return restored(st)
}
