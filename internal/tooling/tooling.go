// Package tooling is the tools that keep, for the person, what a
// project's commands need outside the project — a tool manager's installed
// tools, a toolchain's caches — each a plug-in of one shape. A command the
// framework runs has a home of its own; what a tool keeps under the
// person's home is handed to it by the variables that tool reads, so that
// nothing is fetched or built again, and a project that pins its tools
// finds them.
package tooling

import (
	"maps"
	"slices"
)

// Tool is one tool whose keeping a command is handed.
type Tool struct {
	// Name is the tool's, as people know it.
	Name string
	// Configs are the files by which the tool picks, for a folder, which
	// versions of tools run there: a copy of a project carries them.
	Configs []string
	// Env is the variables, by name, that tell the tool where the person's
	// keeping is, read from the person's environment; only those that
	// lead somewhere.
	Env func(getenv func(string) string, goos string) map[string]string
}

// known is every tool the framework hands on.
var known = []Tool{mise, goToolchain}

// Configs is the files of every tool by which a folder picks its tools'
// versions.
func Configs() []string {
	var out []string
	for _, t := range known {
		out = append(out, t.Configs...)
	}
	return slices.Compact(out)
}

// Env is the variables of every tool, from the person's environment.
func Env(getenv func(string) string, goos string) map[string]string {
	out := map[string]string{}
	for _, t := range known {
		if t.Env != nil {
			maps.Copy(out, t.Env(getenv, goos))
		}
	}
	return out
}

// Known is every tool the framework hands on, each its own copy.
func Known() []Tool { return slices.Clone(known) }
