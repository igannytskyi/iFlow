package ui

import (
	"maps"
	"slices"
)

func sortedStrings[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
