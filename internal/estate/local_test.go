package estate

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// aged writes body at root/rel as a file written long enough ago that its
// metadata is trusted to say it has not moved.
func aged(t *testing.T, root, rel, body string, ago time.Duration) {
	t.Helper()
	put(t, root, rel, body)
	when := time.Now().Add(-ago)
	if err := os.Chtimes(filepath.Join(root, rel), when, when); err != nil {
		t.Fatal(err)
	}
}

func reachedFrom(t *testing.T, l *Local, root, path string) map[string]bool {
	t.Helper()
	rows, err := l.Affects(context.Background(), root, []string{path})
	if err != nil {
		t.Fatalf("Affects(%q): %v", path, err)
	}
	out := map[string]bool{}
	for _, r := range rows {
		out[r.File] = true
	}
	return out
}

// A service asks the same estate for days: a caller written after the first
// question is seen by the next one.
func TestALocalEstateSeesWhatMovedSinceItWasAsked(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	aged(t, root, "shop/core.py", "def total(items):\n    return sum(items)\n", time.Hour)
	l := NewLocal()
	if got := reachedFrom(t, l, root, "shop/core.py"); got["shop/checkout.py"] {
		t.Fatalf("before the caller exists, Affects(shop/core.py) = %v", got)
	}
	aged(t, root, "shop/checkout.py", "from shop.core import total\n\ndef pay(items):\n    return total(items)\n", time.Minute)
	if got := reachedFrom(t, l, root, "shop/core.py"); !got["shop/checkout.py"] {
		t.Errorf("after the caller was written, Affects(shop/core.py) = %v, want shop/checkout.py in it", got)
	}
}

// What was derived of a file that has not moved is taken from the last
// sight of the repository, not derived again.
func TestAFileThatDidNotMoveIsNotDerivedAgain(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	aged(t, root, "shop/core.py", "def total(items):\n    return sum(items)\n", time.Hour)
	aged(t, root, "shop/checkout.py", "from shop.core import total\n", time.Hour)
	l := NewLocal()
	first, err := l.Repo(root).Index()
	if err != nil {
		t.Fatal(err)
	}
	aged(t, root, "shop/checkout.py", "from shop.core import total\n\ndef pay(items):\n    return total(items)\n", time.Minute)
	second, err := l.Repo(root).Index()
	if err != nil {
		t.Fatal(err)
	}
	if first.Files["shop/core.py"] != second.Files["shop/core.py"] {
		t.Errorf("the unmoved shop/core.py was derived again")
	}
	if first.Files["shop/checkout.py"] == second.Files["shop/checkout.py"] {
		t.Errorf("the moved shop/checkout.py was not derived again")
	}
	if got := len(second.Files["shop/checkout.py"].Calls); got == 0 {
		t.Errorf("the moved shop/checkout.py reads as calling nothing")
	}
}

// A file written too recently for its metadata to be trusted is read
// whatever its metadata says.
func TestARecentlyWrittenFileIsReadAgain(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	put(t, root, "shop/core.py", "def total(items):\n    return sum(items)\n")
	l := NewLocal()
	first, err := l.Repo(root).Index()
	if err != nil {
		t.Fatal(err)
	}
	second, err := l.Repo(root).Index()
	if err != nil {
		t.Fatal(err)
	}
	if first.Files["shop/core.py"] == second.Files["shop/core.py"] {
		t.Errorf("a file written just now was trusted by its metadata")
	}
}
