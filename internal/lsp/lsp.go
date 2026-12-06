// Package lsp asks a language server what is wrong with files as they
// stand: the errors an editor underlines, which a server finds in a moment
// where a language's own build takes seconds, or, for a language with no
// build, does not find at all. It speaks as much of the Language Server
// Protocol as that needs, and no more.
package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Diagnostic is one thing a server says is wrong with a file.
type Diagnostic struct {
	File    string // relative to the root, with forward slashes
	Line    int    // from 1
	Column  int    // from 1
	Error   bool   // an error, not a warning, a hint or a note
	Message string
}

// String is the diagnostic as a compiler writes one: file:line:column:
// message, which whoever reads a build's faults reads.
func (d Diagnostic) String() string {
	return fmt.Sprintf("%s:%d:%d: %s", d.File, d.Line, d.Column, d.Message)
}

// Server is one language server, started on a root. Its methods may be
// called from any goroutine, one at a time.
type Server struct {
	root string
	cmd  *exec.Cmd
	in   io.WriteCloser
	pull bool // the server answers when asked, rather than only telling

	write sync.Mutex // one message at a time on the way in

	mu        sync.Mutex
	next      int
	waiting   map[int]chan reply
	told      map[string]told // the latest diagnostics pushed, by URI
	versions  map[string]int  // the version of each file opened, by URI
	moved     chan struct{}   // closed and made again whenever something is told
	ended     error           // why the server can no longer be asked
	readEnded chan struct{}
}

// told is the diagnostics last pushed for a file, and how many pushes for
// it came before them.
type told struct {
	n     int
	diags []Diagnostic
}

type reply struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// message is anything on the wire: a request, a notification or a reply.
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	reply
}

// Start starts the server command runs, in root, and opens a session with
// it on root, waiting for it as long as ctx lets it. The server runs until
// Close ends it.
func Start(ctx context.Context, root string, command []string) (*Server, error) {
	if len(command) == 0 {
		return nil, errors.New("lsp: no command")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Dir = abs
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("lsp: %s: %w", command[0], err)
	}
	s := &Server{root: abs, cmd: cmd, in: in, waiting: map[int]chan reply{}, told: map[string]told{},
		versions: map[string]int{}, moved: make(chan struct{}), readEnded: make(chan struct{})}
	go s.read(bufio.NewReader(out)) // ends when the server closes its output
	var init struct {
		Capabilities struct {
			DiagnosticProvider json.RawMessage `json:"diagnosticProvider"`
		} `json:"capabilities"`
	}
	uri := fileURI(abs)
	err = s.call(ctx, "initialize", map[string]any{
		"processId": os.Getpid(), "rootUri": uri, "rootPath": abs,
		"workspaceFolders": []map[string]string{{"uri": uri, "name": filepath.Base(abs)}},
		"capabilities": map[string]any{
			"textDocument": map[string]any{
				"publishDiagnostics": map[string]any{"versionSupport": true},
				"diagnostic":         map[string]any{},
				"synchronization":    map[string]any{"didSave": false},
			},
			"workspace": map[string]any{"workspaceFolders": true, "configuration": true},
		},
	}, &init)
	if err != nil {
		s.kill()
		return nil, err
	}
	s.pull = len(init.Capabilities.DiagnosticProvider) > 0 && string(init.Capabilities.DiagnosticProvider) != "null"
	if err := s.notify("initialized", map[string]any{}); err != nil {
		s.kill()
		return nil, err
	}
	return s, nil
}

// Diagnose is what the server finds wrong with files — paths relative to
// the root — as they stand on disk now, each opened, or changed to what it
// holds now, first. It waits for an answer as long as ctx lets it.
func (s *Server) Diagnose(ctx context.Context, files []string) ([]Diagnostic, error) {
	type opened struct {
		uri string
		n   int // pushes for it before this change
	}
	var asked []opened
	for _, f := range files {
		abs := filepath.Join(s.root, filepath.FromSlash(f))
		text, err := os.ReadFile(abs)
		if err != nil {
			continue // a file removed has nothing to say
		}
		uri := fileURI(abs)
		s.mu.Lock()
		v, open := s.versions[uri]
		s.versions[uri] = v + 1
		n := s.told[uri].n
		s.mu.Unlock()
		if open {
			err = s.notify("textDocument/didChange", map[string]any{
				"textDocument":   map[string]any{"uri": uri, "version": v + 1},
				"contentChanges": []map[string]string{{"text": string(text)}},
			})
		} else {
			err = s.notify("textDocument/didOpen", map[string]any{
				"textDocument": map[string]any{"uri": uri, "languageId": languageID(f), "version": 1, "text": string(text)},
			})
		}
		if err != nil {
			return nil, err
		}
		asked = append(asked, opened{uri, n})
	}
	var out []Diagnostic
	for _, a := range asked {
		var diags []Diagnostic
		var err error
		if s.pull {
			diags, err = s.pulled(ctx, a.uri)
		} else {
			diags, err = s.pushed(ctx, a.uri, a.n)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, diags...)
	}
	return out, nil
}

// pulled asks the server for a file's diagnostics.
func (s *Server) pulled(ctx context.Context, uri string) ([]Diagnostic, error) {
	var r struct {
		Items []wireDiagnostic `json:"items"`
	}
	if err := s.call(ctx, "textDocument/diagnostic", map[string]any{"textDocument": map[string]string{"uri": uri}}, &r); err != nil {
		return nil, err
	}
	return s.diagnostics(uri, r.Items), nil
}

// pushed waits until the server tells a file's diagnostics after the n it
// told before the file was changed.
func (s *Server) pushed(ctx context.Context, uri string, n int) ([]Diagnostic, error) {
	for {
		s.mu.Lock()
		t, moved, ended := s.told[uri], s.moved, s.ended
		s.mu.Unlock()
		if t.n > n {
			return t.diags, nil
		}
		if ended != nil {
			return nil, ended
		}
		select {
		case <-moved:
		case <-ctx.Done():
			return nil, fmt.Errorf("lsp: %s told nothing of %s: %w", s.cmd.Path, uri, ctx.Err())
		}
	}
}

// Close ends the session and the server, asking it to end first and
// waiting for it as long as ctx lets it: a server that does not end when
// told is then ended.
func (s *Server) Close(ctx context.Context) {
	if s.call(ctx, "shutdown", nil, nil) == nil {
		_ = s.notify("exit", nil)
	}
	_ = s.in.Close()
	select {
	case <-s.readEnded:
	case <-ctx.Done():
	}
	s.kill()
}

func (s *Server) kill() {
	if s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
	_ = s.cmd.Wait()
}

// call sends a request and decodes its result into result, where given.
func (s *Server) call(ctx context.Context, method string, params, result any) error {
	s.mu.Lock()
	if s.ended != nil {
		err := s.ended
		s.mu.Unlock()
		return err
	}
	s.next++
	id := s.next
	ch := make(chan reply, 1)
	s.waiting[id] = ch
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.waiting, id)
		s.mu.Unlock()
	}()
	if err := s.send(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return err
	}
	select {
	case r, ok := <-ch:
		if !ok {
			return s.endedErr()
		}
		if r.Error != nil {
			return fmt.Errorf("lsp: %s: %s (%d)", method, r.Error.Message, r.Error.Code)
		}
		if result != nil && len(r.Result) > 0 {
			return json.Unmarshal(r.Result, result)
		}
		return nil
	case <-ctx.Done():
		return fmt.Errorf("lsp: %s: %w", method, ctx.Err())
	}
}

func (s *Server) endedErr() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ended
}

func (s *Server) notify(method string, params any) error {
	return s.send(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

// send writes one message, framed as the protocol frames it.
func (s *Server) send(m any) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	s.write.Lock()
	defer s.write.Unlock()
	if _, err := fmt.Fprintf(s.in, "Content-Length: %d\r\n\r\n%s", len(b), b); err != nil {
		return fmt.Errorf("lsp: the server stopped listening: %w", err)
	}
	return nil
}

// read reads what the server says until it closes its output: replies to
// what was asked, diagnostics it tells, and requests of its own, each
// answered at once so that it never waits on this side.
func (s *Server) read(r *bufio.Reader) {
	defer close(s.readEnded)
	tp := textproto.NewReader(r)
	for {
		head, err := tp.ReadMIMEHeader()
		if err != nil {
			s.end(fmt.Errorf("lsp: the server ended: %w", err))
			return
		}
		n, err := strconv.Atoi(head.Get("Content-Length"))
		if err != nil {
			s.end(fmt.Errorf("lsp: a message with no length: %w", err))
			return
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(r, body); err != nil {
			s.end(fmt.Errorf("lsp: the server ended in a message: %w", err))
			return
		}
		var m message
		if json.Unmarshal(body, &m) != nil {
			continue
		}
		switch {
		case m.Method == "" && len(m.ID) > 0:
			id, _ := strconv.Atoi(string(m.ID))
			s.mu.Lock()
			ch := s.waiting[id]
			s.mu.Unlock()
			if ch != nil {
				ch <- m.reply
			}
		case m.Method == "textDocument/publishDiagnostics":
			var p struct {
				URI         string           `json:"uri"`
				Diagnostics []wireDiagnostic `json:"diagnostics"`
			}
			if json.Unmarshal(m.Params, &p) == nil {
				s.mu.Lock()
				t := s.told[p.URI]
				s.told[p.URI] = told{n: t.n + 1, diags: s.diagnostics(p.URI, p.Diagnostics)}
				close(s.moved)
				s.moved = make(chan struct{})
				s.mu.Unlock()
			}
		case len(m.ID) > 0:
			// A request of the server's own: nothing is configured, and
			// whatever it registers or reports is taken.
			var result any
			if m.Method == "workspace/configuration" {
				var p struct {
					Items []json.RawMessage `json:"items"`
				}
				_ = json.Unmarshal(m.Params, &p)
				result = make([]any, len(p.Items))
			}
			_ = s.send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
		}
	}
}

// end records why the server can no longer be asked, and lets everyone
// waiting on it go.
func (s *Server) end(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended != nil {
		return
	}
	s.ended = err
	for id, ch := range s.waiting {
		close(ch)
		delete(s.waiting, id)
	}
	close(s.moved)
	s.moved = make(chan struct{})
}

type wireDiagnostic struct {
	Range struct {
		Start struct {
			Line      int `json:"line"`
			Character int `json:"character"`
		} `json:"start"`
	} `json:"range"`
	Severity int    `json:"severity"`
	Message  string `json:"message"`
}

// diagnostics is what the server said of uri, as this package says it.
func (s *Server) diagnostics(uri string, in []wireDiagnostic) []Diagnostic {
	file := uri
	if u, err := url.Parse(uri); err == nil {
		if rel, err := filepath.Rel(s.root, u.Path); err == nil {
			file = filepath.ToSlash(rel)
		}
	}
	out := make([]Diagnostic, 0, len(in))
	for _, d := range in {
		// A server that leaves the severity out means an error.
		out = append(out, Diagnostic{File: file, Line: d.Range.Start.Line + 1, Column: d.Range.Start.Character + 1,
			Error: d.Severity <= 1, Message: strings.TrimSpace(d.Message)})
	}
	slices.SortStableFunc(out, func(a, b Diagnostic) int { return a.Line - b.Line })
	return out
}

func fileURI(abs string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}).String()
}

// languageID is the language a file is in, as the protocol names it.
func languageID(file string) string {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".go":
		return "go"
	case ".py":
		return "python"
	case ".ts":
		return "typescript"
	case ".tsx":
		return "typescriptreact"
	case ".js", ".cjs", ".mjs":
		return "javascript"
	case ".jsx":
		return "javascriptreact"
	case ".rs":
		return "rust"
	case ".java":
		return "java"
	case ".kt", ".kts":
		return "kotlin"
	}
	return strings.TrimPrefix(filepath.Ext(file), ".")
}
