package protocol

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/coder/websocket"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// Path is where a service takes the protocol over a WebSocket.
const Path = "/rpc"

// MinToken is the shortest token a service is spoken to with: 32 bytes,
// written as 64 hexadecimal digits.
const MinToken = 64

// maxMessage is the longest message read off a WebSocket: a whole diff, or
// a unit's trace, is one message.
const maxMessage = 64 << 20

// Remote says whether addr is a service elsewhere, spoken to over a
// WebSocket (ws:// or wss://), rather than a socket on this machine.
func Remote(addr string) bool {
	return strings.HasPrefix(addr, "wss://") || strings.HasPrefix(addr, "ws://")
}

// ListenWebSocket listens at addr for screens speaking the protocol over a
// WebSocket at Path, each with token. The address must be this machine's
// own (loopback): the connection is plain, and TLS is the front's, a
// process apart that holds the certificate. A request without the token is
// refused before a message is read.
func ListenWebSocket(ctx context.Context, addr, token string) (net.Listener, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil, fmt.Errorf("the service listens on this machine's own address only (127.0.0.1, ::1), not %s: TLS is the front's", host)
	}
	if len(token) < MinToken {
		return nil, fmt.Errorf("the token is %d characters; it must be at least %d", len(token), MinToken)
	}
	var lc net.ListenConfig
	tl, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	l := &wsListener{tcp: tl, token: []byte(token), conns: make(chan net.Conn), done: make(chan struct{})}
	l.srv = &http.Server{Handler: l, ReadHeaderTimeout: tuning.Timings().Header.D()}
	go func() { _ = l.srv.Serve(tl) }()
	return l, nil
}

// wsListener is a net.Listener whose connections are WebSockets accepted by
// an HTTP server of its own.
type wsListener struct {
	tcp   net.Listener
	srv   *http.Server
	token []byte
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func (l *wsListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *wsListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return l.srv.Close()
}

func (l *wsListener) Addr() net.Addr { return l.tcp.Addr() }

func (l *wsListener) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != Path {
		http.NotFound(w, r)
		return
	}
	given, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || subtle.ConstantTimeCompare([]byte(given), l.token) != 1 {
		http.Error(w, "the token is not the service's", http.StatusUnauthorized)
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(maxMessage)
	c := &endingConn{Conn: websocket.NetConn(context.Background(), ws, websocket.MessageText), ended: make(chan struct{})}
	select {
	case l.conns <- c:
	case <-l.done:
		_ = c.Close()
		return
	}
	// The connection is the handler's for as long as it lasts.
	select {
	case <-c.ended:
	case <-l.done:
		_ = c.Close()
	}
}

// endingConn says when it is closed.
type endingConn struct {
	net.Conn
	once  sync.Once
	ended chan struct{}
}

func (c *endingConn) Close() error {
	c.once.Do(func() { close(c.ended) })
	return c.Conn.Close()
}

// ErrToken is a service that would not take the token it was given.
var ErrToken = errors.New("the service refused the token")

// dialWebSocket connects to the service at addr over a WebSocket, with
// token.
func dialWebSocket(ctx context.Context, addr, token string, h Handler) (*Conn, error) {
	u, err := url.Parse(addr)
	if err != nil {
		return nil, err
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = Path
	}
	ws, resp, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer " + token}},
	})
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusUnauthorized {
			return nil, fmt.Errorf("%s: %w", addr, ErrToken)
		}
		return nil, err
	}
	ws.SetReadLimit(maxMessage)
	return NewConn(websocket.NetConn(context.Background(), ws, websocket.MessageText), h), nil
}
