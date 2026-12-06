package protocol

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/igannytskyi/iflow/internal/keychain"
)

// Handler answers a call or hears a notification from the other side. For a
// notification what it answers is dropped. An error it returns that is an
// *Error goes back as it is; any other, as a call refused, with its words.
type Handler func(ctx context.Context, c *Conn, method string, params json.RawMessage) (any, error)

// Conn is one side of a connection: it calls the other side, answers the
// other side's calls, and hears its notifications. It is safe for use by
// several goroutines.
type Conn struct {
	rw     io.ReadWriteCloser
	handle Handler
	ctx    context.Context
	cancel context.CancelFunc

	wmu sync.Mutex
	enc *json.Encoder

	next    atomic.Int64
	mu      sync.Mutex
	pending map[int64]chan Message
	err     error
}

// NewConn begins reading rw; h answers what the other side sends, and may be
// nil for a side that is only ever called back with notifications it does
// not need.
func NewConn(rw io.ReadWriteCloser, h Handler) *Conn {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Conn{rw: rw, handle: h, ctx: ctx, cancel: cancel, enc: json.NewEncoder(rw), pending: map[int64]chan Message{}}
	go c.read()
	return c
}

// Done is closed when the connection ends.
func (c *Conn) Done() <-chan struct{} { return c.ctx.Done() }

// Err is why the connection ended, once it has.
func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Close ends the connection.
func (c *Conn) Close() error {
	c.cancel()
	return c.rw.Close()
}

// Call calls method with params on the other side and decodes its answer
// into result, which may be nil. A Conn never dialled answers that it is
// not connected.
func (c *Conn) Call(ctx context.Context, method string, params, result any) error {
	if c == nil {
		return errors.New("not connected to the service")
	}
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	id := c.next.Add(1)
	ch := make(chan Message, 1)
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return c.err
	}
	c.pending[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()
	if err := c.send(Message{JSONRPC: "2.0", ID: &id, Method: method, Params: raw}); err != nil {
		return err
	}
	select {
	case m := <-ch:
		if m.Error != nil {
			return m.Error
		}
		if result == nil || len(m.Result) == 0 {
			return nil
		}
		return json.Unmarshal(m.Result, result)
	case <-ctx.Done():
		return ctx.Err()
	case <-c.ctx.Done():
		if err := c.Err(); err != nil {
			return err
		}
		return io.EOF
	}
}

// Notify tells the other side something, asking no answer.
func (c *Conn) Notify(method string, params any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return c.send(Message{JSONRPC: "2.0", Method: method, Params: raw})
}

func (c *Conn) send(m Message) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.enc.Encode(m)
}

// read takes every message the other side sends until the connection ends:
// answers go to who waits for them, calls and notifications to the handler.
func (c *Conn) read() {
	dec := json.NewDecoder(c.rw)
	for {
		var m Message
		err := dec.Decode(&m)
		if err != nil {
			c.mu.Lock()
			if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
				c.err = io.EOF
			} else {
				c.err = fmt.Errorf("the connection could not be read: %w", err)
			}
			c.mu.Unlock()
			c.cancel()
			_ = c.rw.Close()
			return
		}
		switch {
		case m.Method == "" && m.ID != nil:
			c.mu.Lock()
			ch := c.pending[*m.ID]
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
		case m.Method != "" && m.ID == nil:
			// Notifications are heard in the order they were sent: what a run
			// tells of itself is told in order.
			c.answer(m)
		case m.Method != "":
			go c.answer(m)
		}
	}
}

func (c *Conn) answer(m Message) {
	var result any
	var err error
	if c.handle == nil {
		err = &Error{Code: MethodNotFound, Message: m.Method + " is not answered here"}
	} else {
		result, err = c.handle(c.ctx, c, m.Method, m.Params)
	}
	if m.ID == nil {
		return // a notification is answered by nothing
	}
	reply := Message{JSONRPC: "2.0", ID: m.ID}
	var e *Error
	switch {
	case errors.As(err, &e):
		reply.Error = e
	case err != nil:
		reply.Error = &Error{Code: Refused, Message: err.Error()}
	default:
		raw, merr := json.Marshal(result)
		if merr != nil {
			reply.Error = &Error{Code: InternalError, Message: merr.Error()}
		} else {
			reply.Result = raw
		}
	}
	_ = c.send(reply)
}

// Decode reads params into v, or says the params are not what the method
// takes.
func Decode(params json.RawMessage, v any) error {
	if len(params) == 0 {
		params = []byte("null")
	}
	if err := json.Unmarshal(params, v); err != nil {
		return &Error{Code: InvalidParams, Message: err.Error()}
	}
	return nil
}

// Socket is where a service on this machine listens: IFLOW_SOCKET where it
// is set to a path, else beside the person's iflow configuration.
func Socket() string {
	if s := os.Getenv("IFLOW_SOCKET"); s != "" && !Remote(s) {
		return s
	}
	return filepath.Join(configDir(), "serve.sock")
}

// Address is the service a screen speaks to: IFLOW_SOCKET where it is set,
// else the remote one this machine was given (iflow remote add), else the
// socket of a service on this machine.
func Address() string {
	if s := os.Getenv("IFLOW_SOCKET"); s != "" {
		return s
	}
	if r, err := LoadRemote(); err == nil && r.Address != "" {
		return r.Address
	}
	return Socket()
}

// RemoteConfig is the service elsewhere this machine's screens speak to.
// Its token is not kept here: it is in the keychain, under KeychainService
// and the address's host.
type RemoteConfig struct {
	Address string `json:"address"`
}

// KeychainService is the keychain item a remote service's token is kept
// under, its account the service's host.
const KeychainService = "iflow.remote"

// RemoteFile is where the remote service is named.
func RemoteFile() string { return filepath.Join(configDir(), "remote.json") }

// LoadRemote is the remote service this machine was given; a machine given
// none has a file not there.
func LoadRemote() (RemoteConfig, error) {
	var r RemoteConfig
	b, err := os.ReadFile(RemoteFile())
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return r, fmt.Errorf("%s: %w", RemoteFile(), err)
	}
	if !Remote(r.Address) {
		return r, fmt.Errorf("%s names %q, which is no ws:// or wss:// address", RemoteFile(), r.Address)
	}
	return r, nil
}

// Host is the host of a remote address, the account its token is kept
// under.
func Host(addr string) string {
	u, err := url.Parse(addr)
	if err != nil {
		return addr
	}
	return u.Host
}

// Token is what a remote service at addr is spoken to with: IFLOW_TOKEN
// where it is set, else what the keychain keeps for its host.
func Token(addr string) (string, error) {
	if t := strings.TrimSpace(os.Getenv("IFLOW_TOKEN")); t != "" {
		return t, nil
	}
	if t := keychain.Get(KeychainService, Host(addr)); t != "" {
		return t, nil
	}
	return "", fmt.Errorf("no token for %s: iflow remote add %s, with the token on its standard input, or set IFLOW_TOKEN", addr, addr)
}

func configDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "iflow")
}

// Dial connects to the service at addr — a socket on this machine, or a
// remote one's ws:// or wss:// address — with h hearing what it sends.
func Dial(ctx context.Context, addr string, h Handler) (*Conn, error) {
	if Remote(addr) {
		token, err := Token(addr)
		if err != nil {
			return nil, err
		}
		return dialWebSocket(ctx, addr, token, h)
	}
	var d net.Dialer
	nc, err := d.DialContext(ctx, "unix", addr)
	if err != nil {
		return nil, err
	}
	return NewConn(nc, h), nil
}
