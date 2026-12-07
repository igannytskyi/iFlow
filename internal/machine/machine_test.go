package machine

import (
	"context"
	"errors"
	"testing"
	"time"
)

// No more heavy commands run at once than the machine has slots for: one
// more waits until a slot is let go, or gives up when its run is stopped.
func TestHeavyCommandsShareTheMachine(t *testing.T) {
	const n = 3
	Share(n)
	var held []func()
	for range n {
		r, err := Hold(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, r)
	}
	stopped, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := Hold(stopped); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("one more than the slots ran: %v", err)
	}
	got := make(chan func(), 1)
	go func() {
		r, err := Hold(context.Background())
		if err != nil {
			t.Error(err)
		}
		got <- r
	}()
	held[0]()
	select {
	case r := <-got:
		r()
	case <-time.After(5 * time.Second):
		t.Fatal("a slot let go was never taken")
	}
	for _, r := range held[1:] {
		r()
	}
}
