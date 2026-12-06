package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/textproto"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The test binary is the language server too, when it is started so: a
// server that says every line holding BROKEN is an error and every line
// holding odd a warning, telling it unasked (push) or when asked (pull).
func TestMain(m *testing.M) {
	if mode := os.Getenv("IFLOW_LSP_STUB"); mode != "" {
		stubServer(mode, os.Stdin, os.Stdout)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func stubServer(mode string, in io.Reader, out io.Writer) {
	r := bufio.NewReader(in)
	tp := textproto.NewReader(r)
	send := func(m map[string]any) {
		b, _ := json.Marshal(m)
		fmt.Fprintf(out, "Content-Length: %d\r\n\r\n%s", len(b), b)
	}
	texts := map[string]string{}
	diags := func(uri string) []map[string]any {
		out := []map[string]any{}
		for i, l := range strings.Split(texts[uri], "\n") {
			for word, sev := range map[string]int{"BROKEN": 1, "odd": 2} {
				if at := strings.Index(l, word); at >= 0 {
					out = append(out, map[string]any{"range": map[string]any{"start": map[string]int{"line": i, "character": at}}, "severity": sev, "message": word + " here"})
				}
			}
		}
		return out
	}
	for {
		head, err := tp.ReadMIMEHeader()
		if err != nil {
			return
		}
		n, _ := strconv.Atoi(head.Get("Content-Length"))
		body := make([]byte, n)
		if _, err := io.ReadFull(r, body); err != nil {
			return
		}
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				TextDocument struct {
					URI  string `json:"uri"`
					Text string `json:"text"`
				} `json:"textDocument"`
				ContentChanges []struct {
					Text string `json:"text"`
				} `json:"contentChanges"`
			} `json:"params"`
		}
		if json.Unmarshal(body, &m) != nil || (m.Method == "" && len(m.ID) > 0) {
			continue // a reply to what it asked
		}
		uri := m.Params.TextDocument.URI
		switch m.Method {
		case "initialize":
			caps := map[string]any{"textDocumentSync": 1}
			if mode == "pull" {
				caps["diagnosticProvider"] = map[string]any{"interFileDependencies": false}
			}
			send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"capabilities": caps}})
			// A request of its own, which must be answered for it to go on.
			send(map[string]any{"jsonrpc": "2.0", "id": "cfg", "method": "workspace/configuration", "params": map[string]any{"items": []any{map[string]any{}}}})
		case "textDocument/didOpen", "textDocument/didChange":
			texts[uri] = m.Params.TextDocument.Text
			if len(m.Params.ContentChanges) > 0 {
				texts[uri] = m.Params.ContentChanges[0].Text
			}
			if mode == "push" {
				send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics", "params": map[string]any{"uri": uri, "diagnostics": diags(uri)}})
			}
		case "textDocument/diagnostic":
			send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"kind": "full", "items": diags(uri)}})
		case "shutdown":
			send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": nil})
		case "exit":
			return
		}
	}
}

// What a server finds wrong with a file is answered, and answered again as
// the file changes, whether the server tells it unasked or when asked.
func TestAServerSaysWhatIsWrongWithAFileAsItStands(t *testing.T) {
	t.Setenv("IFLOW_LSP_STUB", "") // set per server below; the test changes the environment
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"push", "pull"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("IFLOW_LSP_STUB", mode)
			root := t.TempDir()
			write := func(text string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(root, "a.go"), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write("package a\nvar x = BROKEN\nodd\n")
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			s, err := Start(ctx, root, []string{self})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close(ctx)

			got, err := s.Diagnose(ctx, []string{"a.go"})
			want := []Diagnostic{{File: "a.go", Line: 2, Column: 9, Error: true, Message: "BROKEN here"}, {File: "a.go", Line: 3, Column: 1, Message: "odd here"}}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("Diagnose(a.go) = %v, %v; want %v", got, err, want)
			}
			write("package a\nvar x = 1\n")
			if got, err := s.Diagnose(ctx, []string{"a.go"}); err != nil || len(got) != 0 {
				t.Errorf("Diagnose(a.go) after it was mended = %v, %v; want nothing", got, err)
			}
		})
	}
}

// A diagnostic is written as a compiler writes a fault, so that whoever
// reads a build's faults reads it.
func TestADiagnosticReadsAsACompilersFault(t *testing.T) {
	t.Parallel()
	d := Diagnostic{File: "pkg/a.go", Line: 3, Column: 7, Error: true, Message: "undefined: x"}
	if got, want := d.String(), "pkg/a.go:3:7: undefined: x"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}
