package ui

import (
	"encoding/json"
	"slices"
)

// The tabs are kept between sessions, as a terminal of sessions restores
// its tabs: the window opens on the tasks it had open. A run the window
// held is not kept by its key — the run is the service's, and found again
// there — only tasks known by their change's folder.

// savedTab is a tab as kept: the project's folder and the task's key.
type savedTab struct {
	Path string `json:"path"`
	Key  string `json:"key"`
}

// keepLayout writes the tabs open to the settings, where they differ from
// what is kept.
func (u *UI) keepLayout() {
	var tabs []savedTab
	for _, t := range u.tabs {
		if t.key != runKey {
			tabs = append(tabs, savedTab{t.path, t.key})
		}
	}
	was, _ := json.Marshal(u.settings.Tabs)
	now, _ := json.Marshal(tabs)
	if string(was) == string(now) {
		return
	}
	u.settings.Tabs = tabs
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
