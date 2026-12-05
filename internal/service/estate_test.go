package service

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/igannytskyi/iflow/internal/estate"
)

// What the estate model says of a project is read by the service and told
// a screen whole: its files, the names each defines, and its regions; a
// service with no estate model says so.
func TestAProjectsEstateIsToldAScreen(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "greeting")
	if out, err := exec.Command("cp", "-R", "../../examples/greeting", root).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v: %s", err, out)
	}
	s := &Service{estate: estate.NewLocal()}
	f, err := s.estateFacts(root)
	if err != nil {
		t.Fatalf("estateFacts(%q): %v", root, err)
	}
	if f.Files == 0 || len(f.Sources) == 0 || len(f.Regions) == 0 {
		t.Errorf("estateFacts(%q) = %d files, %d sources, %d regions; want each read", root, f.Files, len(f.Sources), len(f.Regions))
	}
	if _, err := (&Service{}).estateFacts(root); err == nil {
		t.Error("a service with no estate model answered")
	}
}
