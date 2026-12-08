package service

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/service/protocol"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// Connect speaks to the service at socket as client, starting one apart
// from the screen where none listens: the runs it carries go on when the
// screen closes. A service running an older program than the screen's is
// replaced first, its runs kept and carried on by the new one. How long
// each is waited for, b says.
//
// A remote service (a ws:// or wss:// address) is spoken to as it is: a
// screen neither starts one there nor replaces it — the server is deployed
// to — and one speaking another version of the protocol is refused. So is
// one another keeps on this machine (systemd, see Keeper): where it does
// not listen, as while a deploy restarts it, it is waited for, never
// started beside it.
func Connect(ctx context.Context, b tuning.Service, socket, client string, changed func(run string)) (*Client, error) {
	if protocol.Remote(socket) {
		c, err := Dial(ctx, socket, client, changed)
		if err != nil {
			return nil, err
		}
		if srv := c.Server(); srv.Version != protocol.Version {
			_ = c.Close()
			return nil, fmt.Errorf("the service at %s speaks version %d of the protocol, this program %d: build %s runs there; deploy this one (mise run deploy)",
				socket, srv.Version, protocol.Version, srv.Build)
		}
		return c, nil
	}
	if keeper := Keeper(socket); keeper != "" {
		return await(ctx, b.Filled().Kept.D(), socket, client, changed, keeper)
	}
	if c, err := Dial(ctx, socket, client, changed); err == nil {
		if speaksTo(c.Server()) {
			return c, nil
		}
		if err := Replace(ctx, b, c, socket); err != nil {
			return nil, err
		}
	}
	return Start(ctx, b, socket, client, changed)
}

// Start starts a service at socket, apart from the screen, and connects to
// it as client, waiting for it as long as b says. A service another keeps
// is not started here: its keeper starts it.
func Start(ctx context.Context, b tuning.Service, socket, client string, changed func(run string)) (*Client, error) {
	if keeper := Keeper(socket); keeper != "" {
		return nil, keptError(socket, keeper)
	}
	if err := spawn(socket); err != nil {
		return nil, err
	}
	c, err := await(ctx, b.Filled().Start.D(), socket, client, changed, "")
	if err != nil {
		return nil, fmt.Errorf("the service did not come up at %s: %w", socket, err)
	}
	return c, nil
}

// await connects to the service at socket as client once it listens,
// waiting for it at most within; a service keeper keeps is said to be
// waited for, where it does not come.
func await(ctx context.Context, within time.Duration, socket, client string, changed func(run string), keeper string) (*Client, error) {
	// A service comes up in a few milliseconds: it is looked for at once
	// and then less and less often, up to the most the timing allows.
	tm := tuning.Timings()
	deadline, wait := time.Now().Add(within), tm.DialFirst.D()
	for {
		c, err := Dial(ctx, socket, client, changed)
		if err == nil {
			return c, nil
		}
		if time.Now().After(deadline) {
			if keeper != "" {
				return nil, fmt.Errorf("%w, and did not listen within %s: %v", keptError(socket, keeper), within, err)
			}
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
		wait = min(2*wait, tm.DialMost.D())
	}
}

// keeperFile is where a service another keeps says so, beside its socket.
// It stays when the service stops — that is when it is read — and a
// service run by no keeper takes it away.
func keeperFile(socket string) string { return filepath.Join(filepath.Dir(socket), "keeper") }

// KeeperEnv names what keeps the service a process runs, where something
// does: systemd's unit sets it.
const KeeperEnv = "IFLOW_KEEPER"

// Keeper is what keeps the service at socket, as the last one to listen
// there said: "" where it was started by a screen or by hand, which a
// screen may start and replace.
func Keeper(socket string) string {
	b, err := os.ReadFile(keeperFile(socket))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// Keep says that keeper keeps the service at socket; "" says nothing does.
func Keep(socket, keeper string) error {
	if keeper == "" {
		if err := os.Remove(keeperFile(socket)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return os.WriteFile(keeperFile(socket), []byte(keeper+"\n"), 0o600)
}

// ErrKept is a service another keeps, which a screen neither starts,
// ends nor replaces.
var ErrKept = errors.New("the service is kept by another")

func keptError(socket, keeper string) error {
	return fmt.Errorf("%w: %s keeps the service at %s, and a screen neither starts one beside it nor ends it (%s); a service run by hand with %s unset no longer is", ErrKept, keeper, socket, keeperFile(socket), KeeperEnv)
}

// Replace asks the service c speaks to to end, keeping its runs, and waits
// until it no longer listens at socket, as long as b says. A service
// another keeps is not ended here: its keeper ends it.
func Replace(ctx context.Context, b tuning.Service, c *Client, socket string) error {
	if keeper := Keeper(socket); keeper != "" {
		_ = c.Close()
		return keptError(socket, keeper)
	}
	b = b.Filled()
	_, err := c.Shutdown(ctx, true)
	_ = c.Close()
	if err != nil {
		// A service that ends at once may close before its answer is read:
		// that it is gone is the answer.
		if Gone(ctx, socket, b.Start.D()) == nil {
			return nil
		}
		return fmt.Errorf("the service at %s would not end: %w", socket, err)
	}
	return Gone(ctx, socket, b.End.D())
}

// Gone waits until no service listens at socket, for at most within.
func Gone(ctx context.Context, socket string, within time.Duration) error {
	deadline := time.Now().Add(within)
	for {
		c, err := protocol.Dial(ctx, socket, nil)
		if err != nil {
			return nil
		}
		_ = c.Close()
		if time.Now().After(deadline) {
			return fmt.Errorf("the service at %s still listens after %s", socket, within)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(tuning.Timings().Poll.D()):
		}
	}
}

// spawn starts the service apart from the screen, writing what it says to a
// log beside its socket.
func spawn(socket string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return err
	}
	log, err := os.OpenFile(LogFile(socket), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(self, "service", "run")
	cmd.Env = append(os.Environ(), "IFLOW_SOCKET="+socket)
	cmd.Stdout, cmd.Stderr = log, log
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// LogFile is where the service at socket writes what it says.
func LogFile(socket string) string { return filepath.Join(filepath.Dir(socket), "serve.log") }

// KeepFile is where the service at socket keeps the runs it was asked to
// keep when it ended, for the next one.
func KeepFile(socket string) string { return filepath.Join(filepath.Dir(socket), "kept.json") }

// speaksTo says whether a screen speaks to the service that answered srv as
// it is: one not older than the screen, or an older one carrying runs its
// replacement would lose — the bench's — where it speaks this protocol. A
// screen opened must not end a measurement.
func speaksTo(srv protocol.InitializeResult) bool {
	return !Older(srv) || srv.Unkept > 0 && srv.Version == protocol.Version
}
