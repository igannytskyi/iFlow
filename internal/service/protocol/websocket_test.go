package protocol

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

var token = strings.Repeat("ab", 32)

// serveEcho takes every connection to l and answers "echo" with what it was
// given, telling the caller "told" first.
func serveEcho(t *testing.T, ctx context.Context, addr string) string {
	t.Helper()
	l, err := ListenWebSocket(ctx, addr, token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			nc, err := l.Accept()
			if err != nil {
				return
			}
			NewConn(nc, func(_ context.Context, c *Conn, method string, params json.RawMessage) (any, error) {
				_ = c.Notify("told", "before the answer")
				var s string
				return s, json.Unmarshal(params, &s)
			})
		}
	}()
	return "ws://" + l.Addr().String()
}

func TestTheProtocolGoesOverAWebSocketWithTheToken(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	addr := serveEcho(t, ctx, "127.0.0.1:0")
	t.Setenv("IFLOW_TOKEN", token)

	told := make(chan string, 1)
	c, err := Dial(ctx, addr, func(_ context.Context, _ *Conn, method string, _ json.RawMessage) (any, error) {
		told <- method
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	// A message longer than a WebSocket's default limit goes whole.
	long := strings.Repeat("x", 1<<20)
	var got string
	if err := c.Call(ctx, "echo", long, &got); err != nil {
		t.Fatal(err)
	}
	if got != long {
		t.Fatalf("the answer was %d characters, not %d", len(got), len(long))
	}
	if m := <-told; m != "told" {
		t.Fatalf("the notification heard was %q", m)
	}
}

func TestAWrongTokenIsRefusedBeforeAMessage(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	addr := serveEcho(t, ctx, "127.0.0.1:0")
	t.Setenv("IFLOW_TOKEN", strings.Repeat("cd", 32))
	if _, err := Dial(ctx, addr, nil); !errors.Is(err, ErrToken) {
		t.Fatalf("a wrong token was answered %v, not refused", err)
	}
}

func TestAServiceListensOnItsOwnAddressAloneAndWithALongToken(t *testing.T) {
	ctx := context.Background()
	if _, err := ListenWebSocket(ctx, "0.0.0.0:0", token); err == nil {
		t.Fatal("the service listened on every address, with no TLS before it")
	}
	if _, err := ListenWebSocket(ctx, "127.0.0.1:0", "short"); err == nil {
		t.Fatal("the service took a short token")
	}
}

func TestAnAddressSaysWhetherItIsRemote(t *testing.T) {
	for addr, remote := range map[string]bool{
		"wss://iflow.example.dev": true,
		"ws://127.0.0.1:7433":     true,
		"/tmp/iflow/serve.sock":   false,
	} {
		if Remote(addr) != remote {
			t.Errorf("Remote(%q) = %v", addr, !remote)
		}
	}
	if h := Host("wss://iflow.example.dev/rpc"); h != "iflow.example.dev" {
		t.Errorf("the host is %q", h)
	}
}

func TestASocketSetToARemoteAddressIsNoSocket(t *testing.T) {
	t.Setenv("IFLOW_SOCKET", "wss://iflow.example.dev")
	if Address() != "wss://iflow.example.dev" {
		t.Errorf("the address is %q", Address())
	}
	if Remote(Socket()) {
		t.Errorf("the socket of a service on this machine is %q", Socket())
	}
}
