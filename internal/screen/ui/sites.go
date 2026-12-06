package ui

import (
	"io/fs"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// Service is one service the window speaks to, and whose projects it
// shows, under its name: this machine's, or a server's.
type Service struct {
	// Name is what the sidebar calls it: "this Mac", or the server's host.
	Name string
	// Connect speaks to it, telling changed whenever a run the window
	// watches moves; nil leaves its projects shown but not run.
	Connect func(changed func(run string)) (*service.Client, error)
	// Copies, where set, is the folder the window keeps its copies of the
	// service's projects' changes in: the service is on another machine,
	// and its projects are its own, added there. Unset, the service is this
	// machine's, and its projects are read from this disk.
	Copies string
}

// site is a service the window speaks to, and what the window holds of it.
// Its connection and why there is none are read beside the window, and so
// are atomic; the rest is the frame's.
type site struct {
	Service
	svc atomic.Pointer[service.Client]
	why atomic.Pointer[string] // why there is no connection, where there is none
	// redialed is a connection made anew to a service that replaced the one
	// the window spoke to, for the frame to take; found the runs it carries
	// that the window did not start.
	redialed chan *service.Client
	found    chan []carried
	// added is what the service answered when a project was added to it;
	// addFail why the last could not be.
	added   chan added
	addFail string
	// repoList is what the service said of the repositories its GitHub
	// token reaches, nil until asked; asking is set while it is asked, and
	// reposFound brings the answer to the frame. cloning is the URL of the
	// repository being added, "" while none is.
	repoList   *repos
	asking     bool
	reposFound chan repos
	cloning    string
	// carriedWith is what a run started now would be carried with, as the
	// service last said; modelsNote what went wrong saving or asking for
	// it, if anything. Both are told from beside the window.
	carriedWith atomic.Pointer[protocol.Choice]
	modelsNote  atomic.Pointer[string]
}

func newSite(s Service) *site {
	t := &site{Service: s, redialed: make(chan *service.Client, 1), found: make(chan []carried, 1), added: make(chan added, 1), reposFound: make(chan repos, 1)}
	t.why.Store(new("no service is configured"))
	return t
}

// remote says whether the service is on another machine.
func (s *site) remote() bool { return s.Copies != "" }

// files is where the service's projects are read: the disk, or the copies,
// the service's paths mapped into them.
func (s *site) files() artifact.Files {
	if !s.remote() {
		return artifact.Disk
	}
	return s.copy()
}

// copy is where a server's projects are copied, its paths mapped into it.
func (s *site) copy() artifact.Copy {
	return artifact.Copy{From: string(filepath.Separator), To: s.Copies}
}

// client is the connection to the service, nil where there is none.
func (s *site) client() *service.Client { return s.svc.Load() }

// service is the connection, or why there is none.
func (s *site) service() (*service.Client, error) {
	if c := s.svc.Load(); c != nil {
		return c, nil
	}
	return nil, errNoService(*s.why.Load())
}

// connected keeps c as the connection to the service.
func (s *site) connected(c *service.Client) {
	s.svc.Store(c)
	s.why.Store(new(""))
}

// routes is which service each project's folder belongs to, so that a path
// is read where it is: on this disk, or in the copy of a server's project.
// A path belongs to the project whose folder holds it; no two projects of
// the window have the same folder. Read beside the window, it is guarded.
type routes struct {
	mu    sync.RWMutex
	roots map[string]*site
}

// set says the project at root is the service s's; nil forgets it.
func (r *routes) set(root string, s *site) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.roots == nil {
		r.roots = map[string]*site{}
	}
	if s == nil {
		delete(r.roots, root)
		return
	}
	r.roots[root] = s
}

// site is the service whose project holds path, nil where none does.
func (r *routes) site(path string) *site {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for p := path; ; {
		if s, ok := r.roots[p]; ok {
			return s
		}
		up := filepath.Dir(p)
		if up == p {
			return nil
		}
		p = up
	}
}

// files is where path is read: its project's service's, or the disk.
func (r *routes) files(path string) artifact.Files {
	if s := r.site(path); s != nil {
		return s.files()
	}
	return artifact.Disk
}

// routed reads every path where its project is.
type routed struct{ r *routes }

func (f routed) ReadFile(path string) ([]byte, error) { return f.r.files(path).ReadFile(path) }

func (f routed) Stat(path string) (fs.FileInfo, error) { return f.r.files(path).Stat(path) }

func (f routed) ReadDir(path string) ([]fs.DirEntry, error) { return f.r.files(path).ReadDir(path) }

// runRef is a run as the window holds it: each service numbers its runs
// its own way, so a run is its service's and its id.
type runRef struct {
	s  *site
	id string
}

// String is the run as a notification names it, to be found again when
// the notification is clicked.
func (r runRef) String() string { return r.s.Name + " " + r.id }
