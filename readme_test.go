package iflow

import (
	"os"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/markdown"
)

func blocks(t *testing.T) []markdown.Block {
	t.Helper()
	data, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatalf("read README.md: %v", err)
		return nil
	}
	return markdown.Parse(strings.Split(string(data), "\n"))
}

func text(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatalf("read README.md: %v", err)
		return ""
	}
	return string(data)
}

func TestReadmeBlocksUnderHeadings(t *testing.T) {
	t.Parallel()
	bs := blocks(t)
	if len(bs) == 0 {
		t.Fatal("README.md has no blocks")
	}
	if bs[0].Kind != markdown.Heading || bs[0].Level != 1 || bs[0].Text != "iFlow" {
		t.Fatalf("first block is not the level 1 iFlow heading: %+v", bs[0])
	}

	seen := false
	for i, b := range bs {
		if b.Kind == markdown.Heading {
			if i+1 >= len(bs) {
				t.Fatalf("a heading with no block under it: %q at block %d", b.Text, i)
			}
			if bs[i+1].Kind == markdown.Heading {
				t.Fatalf("a heading with no block under it: %q at block %d", b.Text, i)
			}
			if i > 0 {
				seen = true
			}
			continue
		}
		if !seen {
			if b.Kind == markdown.Paragraph && strings.HasPrefix(b.Text, "[![") {
				continue
			}
			t.Fatalf("block %d is not under a heading: %q", i, b.Text)
		}
	}
}

func TestReadmeNoLongParagraph(t *testing.T) {
	t.Parallel()
	for i, b := range blocks(t) {
		if b.Kind != markdown.Paragraph {
			continue
		}
		words := len(strings.Fields(b.Text))
		if words > 100 {
			t.Fatalf("paragraph at block %d has %d words (limit 100): %q", i, words, b.Text)
		}
	}
}

func TestReadmeKeepsEveryFact(t *testing.T) {
	t.Parallel()
	whole := text(t)
	facts := []string{
		// Commands and mise tasks.
		"mise install",
		"mise run install",
		"mise run build",
		"mise run test",
		"mise run replay",
		"mise run server:keys",
		"mise run server:create",
		"mise run server:setup",
		"mise run server:build",
		"mise run deploy",
		"mise run server:mail-lock",
		"mise run server:log",
		"mise run server:destroy",
		"./mise-tasks/install",
		"iflow tui",
		"iflow desk",
		"iflow run",
		"iflow models",
		"iflow stop",
		"iflow resume",
		"iflow reopen",
		"iflow close",
		"iflow settle",
		"iflow service status",
		"iflow service start",
		"iflow service stop",
		"iflow service restart",
		"iflow service log",
		"iflow check",
		"iflow bench",
		"iflow plan",
		"iflow estate",
		"iflow baseline",
		"iflow measure",
		"iflow adopt",
		"iflow describe",
		"iflow migrate",
		"iflow remote add",
		"security add-generic-password",
		"codesign --force",
		"go run ./cmd/iflow-icon",
		"go test",
		"pytest",
		"node --test",

		// Environment variables.
		"IFLOW_MODEL",
		"IFLOW_EXECUTOR",
		"IFLOW_BUDGET_USD",
		"IFLOW_DOMAIN",
		"IFLOW_REGION",
		"IFLOW_SIZE",
		"OPENROUTER_API_KEY",

		// Setting names.
		"models.json",
		"roles",
		"author",
		"reviewer",
		"planner",
		"executor",
		"provider:model",
		"tuning",
		"stall_time",
		"whole_lines",
		"pack_tokens",
		"claude-code:",
		"Settings",

		// Paths.
		"mise.toml",
		"mise.local.toml",
		"mise-tasks/",
		"bin/",
		"bin/iflow",
		"~/Applications/iFlow.app",
		"~/Library/Application Support/iflow/models.json",
		"~/projects",
		"internal/tuning",
		"internal/screen/icon",
		"deploy/site",
		"examples/greeting",
		"examples/bench.json",
		"docs/",
		"docs/README.md",
		"docs/code.md",
		"AGENTS.md",
		"CLAUDE.md",
		"cmd/iflow",
		"internal/",
		"changes/",
		"test.sh",
		"LICENSES/BUSL-1.1.txt",
		"LICENSES/CC-BY-SA-4.0.txt",
		"LICENSE",
		"go.mod",
		"Contents/Resources/iFlow.icns",
		"Info.plist",
		"CFBundleIconFile",
		"icon.png",
		"iflow.digitalocean",
		"iflow.cloudflare",
		"iflow.github",
		"iflow.openrouter",
		"127.0.0.1",

		// Links.
		"https://mise.jdx.dev",
		"https://github.com/igannytskyi/iFlow/actions/workflows/ci.yml",
		"https://img.shields.io/badge/code-BUSL--1.1-blue",
		"https://img.shields.io/badge/docs-CC%20BY--SA%204.0-lightgrey",
		"https://img.shields.io/github/go-mod/go-version/igannytskyi/iFlow",
		"(docs/)",
		"(docs/README.md)",
		"(docs/code.md)",
		"(AGENTS.md)",
		"(internal/tuning/tuning.go)",
		"(deploy/site)",
		"(LICENSES/BUSL-1.1.txt)",
		"(LICENSES/CC-BY-SA-4.0.txt)",
		"(LICENSE)",

		// Licence terms.
		"BUSL-1.1",
		"CC BY-SA 4.0",
		"AGPL-3.0-or-later",
		"Change Date",
		"Licensor",
		"Illia Gannytskyi",
	}
	for _, fact := range facts {
		if !strings.Contains(whole, fact) {
			t.Errorf("README.md is missing fact: %q", fact)
		}
	}
}
