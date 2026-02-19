package platform

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// Sentinel errors returned by the auth gateway.
var (
	ErrKeyNotFound   = errors.New("api key not found")
	ErrScopeNotAllowed = errors.New("service not in key scopes")
	ErrRateLimited   = errors.New("rate limit exceeded")
)

// TeamKey represents a per-team API key with scoped service access.
type TeamKey struct {
	ID        string
	TeamName  string
	Key       string
	Scopes    []string // allowed service names, e.g. ["risk", "graph"]
	RateLimit int      // max requests per minute
}

// usageEntry tracks per-key daily usage.
type usageEntry struct {
	date  string // "2006-01-02"
	count int64
}

// Gateway manages per-team API key validation, scope enforcement,
// rate limiting, and usage metering.
type Gateway struct {
	mu   sync.RWMutex
	keys map[string]*teamKeyState // keyed by API key string
}

// teamKeyState bundles a TeamKey with its rate limiter and usage meter.
type teamKeyState struct {
	TeamKey
	limiter *rate.Limiter
	usage   usageEntry
}

// NewGateway creates an empty Gateway. Register keys with RegisterKey.
func NewGateway() *Gateway {
	return &Gateway{
		keys: make(map[string]*teamKeyState),
	}
}

// RegisterKey adds (or replaces) a team key in the gateway.
func (g *Gateway) RegisterKey(tk TeamKey) {
	g.mu.Lock()
	defer g.mu.Unlock()

	perSec := rate.Limit(float64(tk.RateLimit) / 60.0)
	burst := tk.RateLimit // allow a full-minute burst
	if burst < 1 {
		burst = 1
	}

	g.keys[tk.Key] = &teamKeyState{
		TeamKey: tk,
		limiter: rate.NewLimiter(perSec, burst),
	}
}

// RevokeKey removes a key from the gateway.
func (g *Gateway) RevokeKey(key string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.keys, key)
}

// ValidateAccess checks that key exists, is allowed to access service,
// and has not exceeded its rate limit. On success it records one usage
// event and returns nil.
func (g *Gateway) ValidateAccess(key, service string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	state, ok := g.keys[key]
	if !ok {
		return ErrKeyNotFound
	}

	// Scope check.
	if !scopeContains(state.Scopes, service) {
		return fmt.Errorf("%w: %s", ErrScopeNotAllowed, service)
	}

	// Rate limit check.
	if !state.limiter.AllowN(time.Now(), 1) {
		return ErrRateLimited
	}

	// Usage metering.
	today := time.Now().UTC().Format("2006-01-02")
	if state.usage.date != today {
		state.usage = usageEntry{date: today, count: 0}
	}
	state.usage.count++

	return nil
}

// Usage returns the call count for key on the given date (formatted
// "2006-01-02"). Returns 0 if the key is unknown or no usage recorded
// for that date.
func (g *Gateway) Usage(key, date string) int64 {
	g.mu.RLock()
	defer g.mu.RUnlock()

	state, ok := g.keys[key]
	if !ok {
		return 0
	}
	if state.usage.date == date {
		return state.usage.count
	}
	return 0
}

// UsageToday is a convenience for Usage(key, today).
func (g *Gateway) UsageToday(key string) int64 {
	today := time.Now().UTC().Format("2006-01-02")
	return g.Usage(key, today)
}

// KeyScopes returns the scopes for a registered key, or nil if unknown.
func (g *Gateway) KeyScopes(key string) []string {
	g.mu.RLock()
	defer g.mu.RUnlock()

	state, ok := g.keys[key]
	if !ok {
		return nil
	}
	// Return a copy.
	out := make([]string, len(state.Scopes))
	copy(out, state.Scopes)
	return out
}

// RegisteredKeys returns the API key strings of all registered keys.
func (g *Gateway) RegisteredKeys() []string {
	g.mu.RLock()
	defer g.mu.RUnlock()

	out := make([]string, 0, len(g.keys))
	for k := range g.keys {
		out = append(out, k)
	}
	return out
}

// ---------- helpers ----------

func scopeContains(scopes []string, target string) bool {
	for _, s := range scopes {
		if s == target || s == "*" {
			return true
		}
	}
	return false
}
