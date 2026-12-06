package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/igannytskyi/iflow/internal/atomicfile"
	"github.com/igannytskyi/iflow/internal/keychain"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

const remoteUsage = `usage: iflow remote add <wss://host>   speak to the service there; its token is read from standard input
       iflow remote status            which service the screens speak to, and whether it answers
       iflow remote remove            speak to the service on this machine again`

// Remote is which service this machine's screens speak to:
// iflow remote <add|status|remove>.
func (app *App) Remote(ctx context.Context, args []string, stdin io.Reader) int {
	switch {
	case len(args) == 2 && args[0] == "add":
		return app.remoteAdd(ctx, args[1], stdin)
	case len(args) == 1 && args[0] == "status":
		return app.remoteStatus(ctx)
	case len(args) == 1 && args[0] == "remove":
		return app.remoteRemove()
	}
	fmt.Fprintln(app.Out, remoteUsage)
	return Misused
}

// remoteAdd keeps addr as the service the screens speak to, and the token
// read from stdin in the keychain, once the service has taken it. The
// token is never an argument, where every process could read it.
func (app *App) remoteAdd(ctx context.Context, addr string, stdin io.Reader) int {
	if !protocol.Remote(addr) {
		return app.fatal(fmt.Errorf("%q is no ws:// or wss:// address", addr))
	}
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return app.fatal(err)
	}
	token := strings.TrimSpace(line)
	if len(token) < protocol.MinToken {
		return app.fatal(fmt.Errorf("the token read from standard input is %d characters; a service's is at least %d", len(token), protocol.MinToken))
	}
	host := protocol.Host(addr)
	if err := keychain.Set(protocol.KeychainService, host, token); err != nil {
		return app.fatal(err)
	}
	c, err := service.Dial(ctx, addr, "iflow remote", nil)
	if err != nil {
		_ = keychain.Delete(protocol.KeychainService, host)
		return app.fatal(fmt.Errorf("the service at %s did not answer, and nothing was kept: %w", addr, err))
	}
	defer c.Close()
	b, err := json.MarshalIndent(protocol.RemoteConfig{Address: addr}, "", "  ")
	if err != nil {
		return app.fatal(err)
	}
	if err := atomicfile.Write(protocol.RemoteFile(), b, 0o600); err != nil {
		return app.fatal(err)
	}
	fmt.Fprintf(app.Out, "the screens speak to %s now; its token is in the keychain as %s, account %s\n", addr, protocol.KeychainService, host)
	app.describeService(c.Server(), addr)
	return OK
}

func (app *App) remoteStatus(ctx context.Context) int {
	addr := protocol.Address()
	if !protocol.Remote(addr) {
		fmt.Fprintf(app.Out, "the screens speak to the service on this machine, at %s\n", addr)
		return OK
	}
	c, err := service.Dial(ctx, addr, "iflow remote", nil)
	if err != nil {
		fmt.Fprintf(app.Out, "the screens speak to %s, which does not answer: %v\n", addr, err)
		return Failed
	}
	defer c.Close()
	app.describeService(c.Server(), addr)
	return OK
}

func (app *App) remoteRemove() int {
	r, err := protocol.LoadRemote()
	if errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(app.Out, "no remote service was given; the screens speak to the one on this machine")
		return OK
	}
	if err := os.Remove(protocol.RemoteFile()); err != nil {
		return app.fatal(err)
	}
	if r.Address != "" {
		_ = keychain.Delete(protocol.KeychainService, protocol.Host(r.Address))
	}
	fmt.Fprintln(app.Out, "the screens speak to the service on this machine again")
	return OK
}
