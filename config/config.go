// Package config is what the framework is set to, kept as files apart from
// its code: the defaults of every bound a person may tune (tuning.json),
// the models a first start chooses (models.json), and the languages the
// framework knows (languages.json). Each file is read by the one package
// whose type it fills, strictly — a key that type does not have, or a
// second value, is refused — so that a mistyped setting fails the build's
// tests rather than becoming a silent zero.
//
// A file may say why a value is what it is, in a "why" object beside the
// values, keyed by the value's path ("agent.stall_time"). Each key must
// name a value the file holds; the reasons are for people and are not read
// into the type.
package config

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

//go:embed *.json
var files embed.FS

// Read fills v from the file named, strictly, and returns the reasons the
// file gives, by path.
func Read(name string, v any) (map[string]string, error) {
	b, err := files.ReadFile(name)
	if err != nil {
		return nil, err
	}
	return Parse(b, v)
}

// Parse fills v from the JSON b, as Read does a file.
func Parse(b []byte, v any) (map[string]string, error) {
	var raw any
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	why := map[string]string{}
	if obj, ok := raw.(map[string]any); ok {
		if w, ok := obj["why"]; ok {
			b2, _ := json.Marshal(w)
			if err := json.Unmarshal(b2, &why); err != nil {
				return nil, fmt.Errorf("why: each reason is a string, by the path of its value: %w", err)
			}
			delete(obj, "why")
			for path := range why {
				if !holds(obj, strings.Split(path, ".")) {
					return nil, fmt.Errorf("why: %s names no value of the file", path)
				}
			}
		}
	}
	b, _ = json.Marshal(raw)
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return nil, err
	}
	return why, nil
}

// holds says whether the path names a value under v: a key of an object,
// or an index of an array that holds one.
func holds(v any, path []string) bool {
	if len(path) == 0 {
		return true
	}
	switch t := v.(type) {
	case map[string]any:
		next, ok := t[path[0]]
		return ok && holds(next, path[1:])
	case []any:
		return slices.ContainsFunc(t, func(e any) bool { return holds(e, path) })
	}
	return false
}
