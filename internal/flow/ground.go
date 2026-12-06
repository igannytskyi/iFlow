package flow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// landingLock is the file under an estate's changes folder whose lock a
// run holds while it enters a change into the estate, or brings the
// estate up to its origin.
const landingLock = ".landing"

// hold takes the estate's landing lock, waiting while another run — in
// this process or another — holds it, and answers with what lets it go.
// Changes are carried side by side, each in copies of its own; what they
// share is the estate itself, and one at a time enters it, as a merge
// queue lets one at a time onto its branch: two entering together would
// each lay itself on ground the other is rewriting. area is where the run
// says it waits.
func (r *Run) hold(ctx context.Context, area int) (func(), error) {
	dir := filepath.Join(r.repo, "changes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, landingLock), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	fd := int(f.Fd())
	release := func() {
		_ = syscall.Flock(fd, syscall.LOCK_UN)
		_ = f.Close()
	}
	err = syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil {
		return release, nil
	}
	if !errors.Is(err, syscall.EWOULDBLOCK) {
		_ = f.Close()
		return nil, err
	}
	r.say(area, "", "another change is entering the estate; this one waits for it")
	got := make(chan error, 1)
	go func() { got <- syscall.Flock(fd, syscall.LOCK_EX) }()
	select {
	case err := <-got:
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		return release, nil
	case <-ctx.Done():
		// The lock, taken after all, is let go at once.
		go func() {
			if <-got == nil {
				release()
				return
			}
			_ = f.Close()
		}()
		return nil, ctx.Err()
	}
}

// published says whether what lands in the estate is offered for review on
// GitHub: the run was given a token, and the estate's origin is there.
func (r *Run) published(ctx context.Context) bool {
	return r.cfg.GitHub != nil && r.cfg.GitHub.Reaches(ctx, r.repo)
}

// bringUp brings the estate up to its origin, under the landing lock, where
// what lands in it is offered for review: what was merged there since —
// this service's own changes among it — is taken, and what landed here and
// is not merged yet stays on it. A checkout that cannot be brought up is
// left as it was, and the run says why. area is where it says so.
func (r *Run) bringUp(ctx context.Context, area int) {
	if !r.published(ctx) {
		return
	}
	release, err := r.hold(ctx, area)
	if err != nil {
		return
	}
	defer release()
	r.syncLocked(ctx, area)
}

// syncLocked is bringUp with the landing lock held already.
func (r *Run) syncLocked(ctx context.Context, area int) {
	moved, err := r.cfg.GitHub.Sync(ctx, r.repo)
	switch {
	case err != nil:
		r.say(area, r.id("SPEC"), "the estate is not brought up to its origin: %v", err)
		if r.dir != "" {
			_ = r.record("landing", r.id("SPEC"), "not brought up to its origin: "+err.Error())
		}
	case moved:
		r.say(area, r.id("SPEC"), "the estate is brought up to its origin: what was merged there since is taken")
	}
}
