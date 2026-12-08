package language

import "regexp"

var rust = Language{
	Name: "cargo test", Probe: []string{"cargo", "--version"}, Tools: []string{"cargo"}, Marks: []string{"Cargo.toml"}, Exts: []string{".rs"},
	Suite:   []string{"cargo", "test"},
	Servers: [][]string{{"rust-analyzer"}},
	NoneRan: regexp.MustCompile(`(?m)^running 0 tests`),
}
