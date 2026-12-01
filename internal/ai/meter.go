package ai

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mighty-mail-filter/internal/store"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

// price is a model's price in US dollars per million tokens: input, output; cache reads and
// writes follow from the input's (0.1× and 1.25×).
type price struct{ In, Out float64 }

// prices are the models' prices (prompts up to 100K tokens, as these are). One not listed — the
// server's fallback, say — is counted as the dearest, not as free.
var prices = map[string]price{
	"claude-haiku-5-5":  {0.10, 0.50},
	"claude-sonnet-5-5": {2, 10},
	"claude-opus-5-5":   {4, 20},
}

func PriceOf(model string) price {
	for name, p := range prices {
		if strings.HasPrefix(model, name) {
			return p
		}
	}
	return price{8, 40}
}

// cost is what an answer cost, in US dollars.
func cost(model string, u anthropic.BetaUsage) float64 {
	p := PriceOf(model)
	tokens := float64(u.InputTokens)*p.In + float64(u.OutputTokens)*p.Out +
		float64(u.CacheReadInputTokens)*p.In*0.1 + float64(u.CacheCreationInputTokens)*p.In*1.25
	return tokens / 1e6
}

// Meter is the month's spending on the AI.
type Meter struct {
	mu       sync.Mutex
	path     string
	Month    string  `json:"month"`
	Dollars  float64 `json:"dollars"`
	Requests int     `json:"requests"`
}

// meter counts the AI's costs; nil (in tests) counts nothing and limits nothing.
var Spending *Meter

func OpenMeter(dir string) (*Meter, error) {
	m := &Meter{path: filepath.Join(dir, "mighty-mail-filter-usage.json")}
	if err := store.ReadJSON(m.path, m); err != nil {
		return nil, err
	}
	return m, nil
}

// roll starts a new month's count when the month changed.
func (m *Meter) roll(now time.Time) {
	if month := now.Format("2006-01"); m.Month != month {
		m.Month, m.Dollars, m.Requests = month, 0, 0
	}
}

// Allow says whether the AI may be asked under the budget.
func (m *Meter) Allow(budget float64) error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.roll(time.Now())
	if m.Dollars >= budget {
		return fmt.Errorf("this month's AI budget of $%.2f is used up ($%.2f) — raise it under Settings, or wait for next month", budget, m.Dollars)
	}
	return nil
}

// Add counts an answer.
func (m *Meter) Add(model string, u anthropic.BetaUsage) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.roll(time.Now())
	m.Dollars += cost(model, u)
	m.Requests++
	store.WriteJSON(m.path, m)
}

// Spent is the month's spending so far.
func (m *Meter) Spent() (dollars float64, requests int) {
	if m == nil {
		return 0, 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.roll(time.Now())
	return m.Dollars, m.Requests
}
