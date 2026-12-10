package models

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// What a model offered through OpenRouter costs is read from OpenRouter's
// catalogue, not written here: prices move, and one written down goes out
// of date unseen. The catalogue is read when the settings are opened, at
// most once in the bounds' PricesFresh, and kept beside models.json, so that without
// the network the last price known is shown, with the day it was read.
// What a run spent is another thing: each answer says its own cost, and
// that is what every record keeps.

// catalogueURL is where OpenRouter lists its models with their prices, as
// config/catalogue.json says.
var catalogueURL = offered().Prices

// listed is what OpenRouter asks for a million tokens of a model, in and
// out.
type listed struct {
	In  float64 `json:"in"`
	Out float64 `json:"out"`
}

// priceList is the catalogue as it is kept: when it was read, and each
// model's price by its OpenRouter id.
type priceList struct {
	At     time.Time         `json:"at"`
	Models map[string]listed `json:"models"`
}

var prices struct {
	sync.Mutex
	list    priceList
	loaded  bool      // read from its file once
	tried   time.Time // when the catalogue was last asked for
	reading bool      // a read of the catalogue is under way
}

// PricesFile is where the catalogue's prices are kept: beside models.json.
func PricesFile() string {
	if f := File(); f != "" {
		return filepath.Join(filepath.Dir(f), "prices.json")
	}
	return ""
}

// PriceOf is what a model costs, as a person reads it: a million tokens in
// and out, for a model served through OpenRouter, with the day the price
// was read when that was not today; "subscription" for Claude Code; "" for
// a model whose price is not known.
func PriceOf(spec string) string {
	provider, name, _ := strings.Cut(spec, ":")
	switch provider {
	case "claude-code":
		return "subscription"
	case "openrouter":
	default:
		return ""
	}
	prices.Lock()
	defer prices.Unlock()
	loadPrices()
	p, ok := prices.list.Models[name]
	if !ok {
		return ""
	}
	s := fmt.Sprintf("$%.2f / $%.2f", p.In, p.Out)
	if at := prices.list.At; !sameDay(at, time.Now()) {
		s += " · " + at.Format("01-02")
	}
	return s
}

// RefreshPrices reads OpenRouter's catalogue again, unless it was asked
// for within the bounds' PricesFresh or is being read; then done is called,
// from the goroutine that read it, if the prices changed. It returns at
// once.
func RefreshPrices(bounds tuning.Models, done func()) {
	b := bounds.Filled()
	prices.Lock()
	if prices.reading || time.Since(prices.tried) < b.PricesFresh.D() {
		prices.Unlock()
		return
	}
	prices.reading, prices.tried = true, time.Now()
	prices.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), b.PricesTime.D())
		defer cancel()
		list, err := readCatalogue(ctx)
		prices.Lock()
		prices.reading = false
		if err == nil {
			prices.list, prices.loaded = list, true
			if f := PricesFile(); f != "" {
				if b, err := json.Marshal(list); err == nil {
					_ = os.WriteFile(f, b, 0o644)
				}
			}
		}
		prices.Unlock()
		if err == nil && done != nil {
			done()
		}
	}()
}

// RateOf is what a model costs a million tokens, in, from cache and out, for
// the model a record names as a run writes that name — provider/model. The
// second value is false where the settings list no price at all for it, so
// that a part whose rate is not listed is never priced at zero.
func RateOf(spec string) (llm.Price, bool) {
	provider, name, ok := strings.Cut(spec, "/")
	if !ok || provider == "" || name == "" || provider == "claude-code" {
		return llm.Price{}, false
	}
	m, err := Load()
	if err != nil {
		return llm.Price{}, false
	}
	p, ok := m.Providers[provider]
	if !ok {
		return llm.Price{}, false
	}
	price, ok := p.Prices[name]
	return price, ok
}

// loadPrices reads the kept catalogue, once; the caller holds the lock.
func loadPrices() {
	if prices.loaded {
		return
	}
	prices.loaded = true
	if f := PricesFile(); f != "" {
		if b, err := os.ReadFile(f); err == nil {
			_ = json.Unmarshal(b, &prices.list)
		}
	}
}

// readCatalogue asks OpenRouter for its models and their prices, which it
// gives a token at a time, as text.
func readCatalogue(ctx context.Context) (priceList, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, catalogueURL, nil)
	if err != nil {
		return priceList{}, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return priceList{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return priceList{}, fmt.Errorf("the catalogue answered %s", resp.Status)
	}
	var got struct {
		Data []struct {
			ID      string `json:"id"`
			Pricing struct {
				Prompt     string `json:"prompt"`
				Completion string `json:"completion"`
			} `json:"pricing"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		return priceList{}, fmt.Errorf("the catalogue does not read: %w", err)
	}
	list := priceList{At: time.Now(), Models: make(map[string]listed, len(got.Data))}
	for _, m := range got.Data {
		in, err1 := strconv.ParseFloat(m.Pricing.Prompt, 64)
		out, err2 := strconv.ParseFloat(m.Pricing.Completion, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		list.Models[m.ID] = listed{In: in * 1e6, Out: out * 1e6}
	}
	if len(list.Models) == 0 {
		return priceList{}, fmt.Errorf("the catalogue lists no priced model")
	}
	return list, nil
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}
