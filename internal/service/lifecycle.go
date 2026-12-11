package service

import (
	"context"
	"crypto/sha256"
	"debug/elf"
	"debug/macho"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/service/protocol"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// A service is replaced, never patched: a screen built later than the
// service it finds asks it to end, keeping the runs it carries, and starts
// the one it was built with, which carries them on. The runs are kept by
// their folders, from which any run can be carried on, so that nothing a
// person started is lost to a new build. A service carrying the bench's
// runs, which are not carried on, is spoken to as it is until they end.

var (
	buildOnce sync.Once
	buildID   string
	builtAt   time.Time
)

// Build is the program this process runs: a name of its code, and when
// the executable was written. The name is what the linker wrote of the
// code — on macOS the Mach-O's UUID, on Linux the Go build ID — which signing
// a copy for an app bundle leaves as it is, so that bin/iflow and its copy
// in iFlow.app, signed apart, are one build; where the executable carries
// neither, it is a hash of the whole file.
func Build() (string, time.Time) {
	buildOnce.Do(func() {
		self, err := os.Executable()
		if err != nil {
			return
		}
		f, err := os.Open(self)
		if err != nil {
			return
		}
		defer f.Close()
		id, err := codeID(f)
		if err != nil {
			return
		}
		buildID = hex.EncodeToString(id)[:12]
		if st, err := f.Stat(); err == nil {
			builtAt = st.ModTime()
		}
	})
	return buildID, builtAt
}

// lcUUID is the Mach-O load command that carries the image's UUID.
const lcUUID macho.LoadCmd = 0x1b

// codeID is what names the code of the executable f: read from its headers
// where the linker wrote a name of it, hashed whole where it did not.
func codeID(f *os.File) ([]byte, error) {
	if m, err := macho.NewFile(f); err == nil {
		for _, l := range m.Loads {
			if raw := l.Raw(); len(raw) >= 24 && m.ByteOrder.Uint32(raw) == uint32(lcUUID) {
				return raw[8:24], nil
			}
		}
	}
	if e, err := elf.NewFile(f); err == nil {
		if s := e.Section(".note.go.buildid"); s != nil {
			if b, err := s.Data(); err == nil && len(b) > 0 {
				sum := sha256.Sum256(b)
				return sum[:], nil
			}
		}
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}

// Older says whether the service that answered res runs an older program
// than this one: another version of the protocol, or another build written
// before this one. A service built later is left as it is, whichever screen
// finds it: two screens of two builds never take turns replacing it.
func Older(res protocol.InitializeResult) bool {
	if res.Version != protocol.Version {
		return true
	}
	id, at := Build()
	return id != "" && res.Build != "" && res.Build != id && at.After(res.BuiltAt)
}

// Later says whether the service that answered res runs a later program than
// this one: the same version of the protocol, and another build written after
// this one. A service of another version, or one whose build either side
// cannot name, is not a later build of this one, and nothing is said of it.
func Later(res protocol.InitializeResult) bool {
	if res.Version != protocol.Version {
		return false
	}
	id, at := Build()
	return id != "" && res.Build != "" && res.Build != id && res.BuiltAt.After(at)
}

// identity is what the service says of itself.
func (s *Service) identity() protocol.InitializeResult {
	id, at := Build()
	s.mu.Lock()
	running, unkept, working := 0, 0, 0
	for _, e := range s.runs {
		e.mu.Lock()
		finished, varied := e.finished, e.varied
		e.mu.Unlock()
		if finished {
			continue
		}
		running++
		if varied {
			unkept++
		}
		if e.run.View().Question == "" {
			working++
		}
	}
	s.mu.Unlock()
	return protocol.InitializeResult{Version: protocol.Version, Server: "iflow", Build: id, BuiltAt: at, PID: os.Getpid(), Since: s.since, Running: running, Unkept: unkept, Working: working}
}

// End ends the service as iflow service stop does, its runs kept for the
// next: what a stopped process does, on SIGTERM — systemd stopping it.
func (s *Service) End() protocol.ShutdownResult { return s.shutdown(true) }

// shutdown ends the service: the runs it carries are stopped — kept first,
// where keep, in the file the next service reads — and, once they have
// ended or a minute has passed, the service stops listening.
func (s *Service) shutdown(keep bool) protocol.ShutdownResult {
	var res protocol.ShutdownResult
	var live []*entry
	s.mu.Lock()
	for _, id := range s.order {
		e := s.runs[id]
		e.mu.Lock()
		done := e.finished
		e.mu.Unlock()
		if done {
			continue
		}
		live = append(live, e)
		if e.varied {
			continue // carried unlike the settings, it is a measurement: carried on with them, it would measure nothing
		}
		v := e.run.View()
		k := protocol.Kept{Dir: v.Dir}
		if v.Dir == "" {
			k = protocol.Kept{Project: e.project, Statement: v.Statement}
		}
		res.Kept = append(res.Kept, k)
	}
	s.mu.Unlock()
	if keep && s.keepFile != "" && len(res.Kept) > 0 {
		if b, err := json.MarshalIndent(res.Kept, "", "  "); err == nil {
			_ = os.WriteFile(s.keepFile, b, 0o600)
		}
	}
	if !keep {
		res.Kept = nil
	}
	go func() {
		// The answer is written before the service stops listening.
		time.Sleep(tuning.Timings().Poll.D())
		for _, e := range live {
			e.mu.Lock()
			e.stopped = true
			kept := !e.varied && keep && s.keepFile != ""
			e.mu.Unlock()
			if kept {
				e.cancel(flow.ErrKept)
			} else {
				e.cancel(nil)
			}
		}
		deadline := time.Now().Add(tuning.Timings().Drain.D())
		for time.Now().Before(deadline) && slices.ContainsFunc(live, func(e *entry) bool {
			e.mu.Lock()
			defer e.mu.Unlock()
			return !e.finished
		}) {
			time.Sleep(tuning.Timings().Poll.D())
		}
		s.quit()
	}()
	return res
}

// carryOnKept carries on the runs the service before this one kept, and
// forgets them: each once.
func (s *Service) carryOnKept() {
	if s.keepFile == "" {
		return
	}
	b, err := os.ReadFile(s.keepFile)
	if err != nil {
		return
	}
	_ = os.Remove(s.keepFile)
	var kept []protocol.Kept
	if json.Unmarshal(b, &kept) != nil {
		return
	}
	for _, k := range kept {
		switch {
		case k.Dir != "":
			_, _ = s.start(projectOf(k.Dir), false, func(changed func()) (Run, error) { return s.maker.Resume(k.Dir, nil, changed) })
		case k.Project != "" && k.Statement != "":
			_, _ = s.start(k.Project, false, func(changed func()) (Run, error) {
				return s.maker.New(protocol.StartParams{Project: k.Project, Statement: k.Statement}, changed)
			})
		}
	}
}

// serveUntil is ctx, ended also when the service is asked to shut down.
func (s *Service) serveUntil(ctx context.Context) context.Context {
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		select {
		case <-s.ended:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx
}

// quit has the service stop listening.
func (s *Service) quit() { s.endOnce.Do(func() { close(s.ended) }) }
