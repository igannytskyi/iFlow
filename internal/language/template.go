package language

import (
	"path/filepath"
	"regexp"
	"strings"
)

// command is a command written as a template, as config/languages.json
// writes one: each element a word as it stands, or one with places filled
// at the call —
//
//	{files}        the element is every file named, one element each
//	{name}         the element is repeated for every name, the name in place
//	{name:quote}   so, the name quoted as a regular expression matches it
//	{names:SEP}    every name, joined by SEP, within the one element
//	{file} {pattern} {path}   one value
//
// A command that names {files} and is given none is no command: there is
// nothing of its language to run it on.
type command []string

// args are the values a command's places are filled with.
type args struct {
	names, files        []string
	file, pattern, path string
}

var place = regexp.MustCompile(`\{(\w+)(?::([^}]*))?\}`)

// expand is c with its places filled from a; nil where c is empty, or
// names {files} and a holds none.
func (c command) expand(a args) []string {
	if len(c) == 0 {
		return nil
	}
	var out []string
	for _, el := range c {
		switch {
		case el == "{files}":
			if len(a.files) == 0 {
				return nil
			}
			out = append(out, a.files...)
		case strings.Contains(el, "{name}") || strings.Contains(el, "{name:"):
			for _, n := range a.names {
				out = append(out, fill(el, a, n))
			}
		default:
			out = append(out, fill(el, a, ""))
		}
	}
	return out
}

// fill is el with every place filled; name is the one name a repeated
// element stands for.
func fill(el string, a args, name string) string {
	return place.ReplaceAllStringFunc(el, func(m string) string {
		p := place.FindStringSubmatch(m)
		switch p[1] {
		case "name":
			if p[2] == "quote" {
				return regexp.QuoteMeta(name)
			}
			return name
		case "names":
			return strings.Join(a.names, p[2])
		case "file":
			return a.file
		case "pattern":
			return a.pattern
		case "path":
			return strings.TrimPrefix(filepath.ToSlash(filepath.Clean(a.path)), "./")
		}
		return m
	})
}

// places is every place a command may name, by its name.
var places = map[string]bool{"files": true, "name": true, "names": true, "file": true, "pattern": true, "path": true}

// unknownPlace is the first place c names that is none of places, or "".
func (c command) unknownPlace() string {
	for _, el := range c {
		for _, p := range place.FindAllStringSubmatch(el, -1) {
			if !places[p[1]] {
				return p[0]
			}
		}
	}
	return ""
}
