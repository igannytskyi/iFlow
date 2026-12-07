package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

// Readier is a model, or an executor, that can say before it is asked
// whether it can be asked at all: its program installed, its key there,
// money left to pay for it. A run asks every one it is carried with before
// anything is spent, so that what the environment lacks stops it there and
// is never taken for a model's failure.
type Readier interface {
	Ready(ctx context.Context) error
}

// Ready says whether the program is installed where it is run from.
func (c ClaudeCode) Ready(context.Context) error {
	if _, err := exec.LookPath(c.binary()); err != nil {
		return fmt.Errorf("%s: the program %s is not installed where the framework runs", c.Name(), c.binary())
	}
	return nil
}

// readyTime is the most the question of whether a server can be paid is
// waited for; unanswered, the run is not stopped on it.
const readyTime = 15 * time.Second

// Ready says, of a model OpenRouter serves, whether its key is there and
// is taken, and whether the account has credit left; of any other server,
// nothing it cannot know without asking it a question.
func (o OpenAI) Ready(ctx context.Context) error {
	if o.Provider != "openrouter" {
		return nil
	}
	if o.Key == "" {
		return fmt.Errorf("%s: no OpenRouter key", o.Name())
	}
	ctx, cancel := context.WithTimeout(ctx, readyTime)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(o.BaseURL, "/")+"/credits", nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+o.Key)
	client := o.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil // not answered: what the run asks it will say
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%s: OpenRouter refuses its key (%s)", o.Name(), resp.Status)
	case resp.StatusCode != http.StatusOK:
		return nil
	}
	var c struct {
		Data struct {
			Total float64 `json:"total_credits"`
			Usage float64 `json:"total_usage"`
		} `json:"data"`
	}
	if json.NewDecoder(resp.Body).Decode(&c) != nil {
		return nil
	}
	if left := c.Data.Total - c.Data.Usage; left <= 0 {
		return fmt.Errorf("%s: the OpenRouter account has no credit left ($%.2f of $%.2f used)", o.Name(), c.Data.Usage, c.Data.Total)
	}
	return nil
}
