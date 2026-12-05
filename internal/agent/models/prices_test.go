package models

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/tuning"
)

// resetPrices forgets what was read, for a test.
func resetPrices() {
	prices.Lock()
	prices.list, prices.loaded, prices.tried, prices.reading = priceList{}, false, time.Time{}, false
	prices.Unlock()
}

// A price is read from OpenRouter's catalogue and kept: shown at once, read
// again from its file without the network, with the day it was read once
// that is not today; and the catalogue is not asked again while fresh.
func TestPricesComeFromTheCatalogue(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		w.Write([]byte(`{"data":[{"id":"amazon/ergo-1.0","pricing":{"prompt":"0.000001","completion":"0.000003"}},{"id":"x/broken","pricing":{"prompt":"","completion":"-"}}]}`))
	}))
	defer srv.Close()
	was := catalogueURL
	catalogueURL = srv.URL
	defer func() { catalogueURL = was }()
	SetFile(filepath.Join(t.TempDir(), "models.json"))
	defer SetFile("")
	resetPrices()
	defer resetPrices()

	if got := PriceOf("openrouter:amazon/ergo-1.0"); got != "" {
		t.Errorf("a price was shown before any was read: %q", got)
	}
	done := make(chan struct{})
	RefreshPrices(tuning.Models{}, func() { close(done) })
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the catalogue was not read")
	}
	if got := PriceOf("openrouter:amazon/ergo-1.0"); got != "$1.00 / $3.00" {
		t.Errorf("price read as %q", got)
	}
	if got := PriceOf("claude-code:sonnet"); got != "subscription" {
		t.Errorf("Claude Code priced %q", got)
	}
	if got := PriceOf("openrouter:x/broken"); got != "" {
		t.Errorf("an unreadable price shown as %q", got)
	}
	RefreshPrices(tuning.Models{}, nil)
	if n := asked.Load(); n != 1 {
		t.Errorf("the catalogue was asked %d times while fresh", n)
	}

	// Without the network: what was kept, with the day it was read.
	catalogueURL = "http://127.0.0.1:1"
	resetPrices()
	prices.Lock()
	loadPrices()
	prices.list.At = prices.list.At.AddDate(0, 0, -3)
	day := prices.list.At.Format("01-02")
	prices.Unlock()
	if got := PriceOf("openrouter:amazon/ergo-1.0"); !strings.HasPrefix(got, "$1.00 / $3.00") || !strings.HasSuffix(got, day) {
		t.Errorf("a kept price reads %q, want it with the day %s", got, day)
	}
}
