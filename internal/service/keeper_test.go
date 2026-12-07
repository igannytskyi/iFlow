package service

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/tuning"
)

// A service systemd keeps is a screen's to wait for, never to start beside
// it nor to end: across a restart the screen reconnects to the one systemd
// starts again, and where none comes it says who keeps it.
func TestAServiceAnotherKeepsIsWaitedForNotStarted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	socket := filepath.Join(shortTemp(t), "s.sock")
	if err := Keep(socket, "systemd"); err != nil {
		t.Fatal(err)
	}
	if k := Keeper(socket); k != "systemd" {
		t.Fatalf("the keeper is %q", k)
	}
	short := tuning.Service{Kept: tuning.Duration(300 * time.Millisecond)}

	if _, err := Connect(ctx, short, socket, "a test", nil); !errors.Is(err, ErrKept) {
		t.Fatalf("a screen finding no service systemd keeps: %v", err)
	}
	if _, err := Start(ctx, short, socket, "a test", nil); !errors.Is(err, ErrKept) {
		t.Fatalf("a service systemd keeps was started by hand: %v", err)
	}
	if err := Gone(ctx, socket, 0); err != nil {
		t.Fatalf("a screen started a service beside the one systemd keeps: %v", err)
	}

	// systemd starts it again while the screen waits.
	go func() {
		time.Sleep(200 * time.Millisecond)
		l, err := Listen(ctx, socket)
		if err != nil {
			t.Error(err)
			return
		}
		_ = New(ctx, Config{Maker: fakeMaker{}, Person: "a test"}).Serve(ctx, l)
	}()
	c, err := Connect(ctx, tuning.Service{Kept: tuning.Duration(10 * time.Second)}, socket, "a test", nil)
	if err != nil {
		t.Fatalf("the screen did not reconnect to the service systemd started again: %v", err)
	}
	if err := Replace(ctx, tuning.Service{}, c, socket); !errors.Is(err, ErrKept) {
		t.Errorf("a screen ended the service systemd keeps: %v", err)
	}
	if c, err := Dial(ctx, socket, "a test", nil); err != nil {
		t.Errorf("the service systemd keeps is gone: %v", err)
	} else {
		_ = c.Close()
	}

	if err := Keep(socket, ""); err != nil || Keeper(socket) != "" {
		t.Errorf("a service run by no keeper left the keeper %q (%v)", Keeper(socket), err)
	}
}
