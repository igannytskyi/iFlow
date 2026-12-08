package ui

import (
	"testing"

	"github.com/igannytskyi/iflow/internal/method/artifact"
)

// A task whose executor went on to a stronger model is marked with it; one
// carried by the first model throughout is not.
func TestTheStrongerModelIsNamed(t *testing.T) {
	cheap := []artifact.Cost{{Area: 1, Model: "a/x, b/y"}, {Area: 4, Model: "or/z-ai/glm-5.3-flash"}}
	if got := strongerModel(cheap); got != "" {
		t.Errorf("a task carried by the first model was marked %q", got)
	}
	strong := append(cheap, artifact.Cost{Area: 4, Model: "or/z-ai/glm-5.3-flash, or/z-ai/glm-5.3"})
	if got := strongerModel(strong); got != "glm-5.3" {
		t.Errorf("marked %q, want glm-5.3", got)
	}
}
