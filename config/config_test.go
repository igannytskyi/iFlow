package config

import (
	"strings"
	"testing"
)

// A file is read strictly: a key the type does not have, a reason for no
// value, and a second value are each refused, saying which.
func TestAFileIsReadStrictly(t *testing.T) {
	t.Parallel()
	type set struct {
		A struct {
			B int `json:"b"`
		} `json:"a"`
	}
	for in, said := range map[string]string{
		`{"a": {"b": 1, "c": 2}}`:              `unknown field "c"`,
		`{"a": {"b": 1}, "why": {"a.c": "x"}}`: "a.c names no value",
		`{"a": {"b": 1}, "why": {"a.b": 3}}`:   "each reason is a string",
	} {
		var v set
		if _, err := Parse([]byte(in), &v); err == nil || !strings.Contains(err.Error(), said) {
			t.Errorf("Parse(%s) = %v, want it to say %q", in, err, said)
		}
	}
	var v set
	why, err := Parse([]byte(`{"a": {"b": 1}, "why": {"a.b": "because"}}`), &v)
	if err != nil || v.A.B != 1 || why["a.b"] != "because" {
		t.Errorf("Parse = %+v, %v, %v; want b 1 and its reason", v, why, err)
	}
}

// Every file built into the program is one Read takes.
func TestEveryFileReads(t *testing.T) {
	t.Parallel()
	entries, err := files.ReadDir(".")
	if err != nil || len(entries) == 0 {
		t.Fatalf("no files: %v", err)
	}
	for _, e := range entries {
		var v any
		if _, err := Read(e.Name(), &v); err != nil {
			t.Errorf("Read(%s): %v", e.Name(), err)
		}
	}
}
