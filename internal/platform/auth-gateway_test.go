package platform

import (
	"errors"
	"testing"
	"time"
)

func newTestGateway() *Gateway {
	g := NewGateway()
	g.RegisterKey(TeamKey{
		ID:        "team-a",
		TeamName:  "Team A",
		Key:       "key-a",
		Scopes:    []string{"risk", "graph"},
		RateLimit: 60, // 1/sec
	})
	g.RegisterKey(TeamKey{
		ID:        "team-b",
		TeamName:  "Team B",
		Key:       "key-b",
		Scopes:    []string{"network"},
		RateLimit: 60,
	})
	return g
}

// --- Acceptance criteria tests ---

func TestValidateAccess_TeamAAllowedServices(t *testing.T) {
	g := newTestGateway()

	for _, svc := range []string{"risk", "graph"} {
		if err := g.ValidateAccess("key-a", svc); err != nil {
			t.Errorf("Team A should access %s, got: %v", svc, err)
		}
	}
}

func TestValidateAccess_TeamBAllowedService(t *testing.T) {
	g := newTestGateway()

	if err := g.ValidateAccess("key-b", "network"); err != nil {
		t.Errorf("Team B should access network, got: %v", err)
	}
}

func TestValidateAccess_TeamBDeniedFromRisk(t *testing.T) {
	g := newTestGateway()

	err := g.ValidateAccess("key-b", "risk")
	if err == nil {
		t.Fatal("Team B should NOT access risk")
	}
	if !errors.Is(err, ErrScopeNotAllowed) {
		t.Errorf("want ErrScopeNotAllowed, got: %v", err)
	}
}

func TestValidateAccess_UnknownKey(t *testing.T) {
	g := newTestGateway()

	err := g.ValidateAccess("key-unknown", "risk")
	if !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("unknown key: want ErrKeyNotFound, got: %v", err)
	}
}

func TestValidateAccess_RateLimitExceeded(t *testing.T) {
	g := NewGateway()
	g.RegisterKey(TeamKey{
		ID:        "team-c",
		TeamName:  "Team C",
		Key:       "key-c",
		Scopes:    []string{"risk"},
		RateLimit: 5, // 5/min, burst=5
	})

	// Exhaust burst.
	for i := 0; i < 5; i++ {
		if err := g.ValidateAccess("key-c", "risk"); err != nil {
			t.Fatalf("request %d should pass within burst: %v", i, err)
		}
	}

	// Next request should be rate-limited.
	err := g.ValidateAccess("key-c", "risk")
	if !errors.Is(err, ErrRateLimited) {
		t.Errorf("want ErrRateLimited, got: %v", err)
	}
}

// --- Unit tests ---

func TestNewGateway(t *testing.T) {
	g := NewGateway()
	if g == nil {
		t.Fatal("NewGateway returned nil")
	}
	if len(g.RegisteredKeys()) != 0 {
		t.Errorf("new gateway should have 0 keys, got %d", len(g.RegisteredKeys()))
	}
}

func TestRegisterKey(t *testing.T) {
	g := NewGateway()
	g.RegisterKey(TeamKey{
		ID: "t1", Key: "k1", Scopes: []string{"secure"}, RateLimit: 60,
	})
	keys := g.RegisteredKeys()
	if len(keys) != 1 || keys[0] != "k1" {
		t.Errorf("RegisteredKeys = %v, want [k1]", keys)
	}
}

func TestRegisterKey_Replace(t *testing.T) {
	g := NewGateway()
	g.RegisterKey(TeamKey{ID: "t1", Key: "k1", Scopes: []string{"a"}, RateLimit: 60})
	g.RegisterKey(TeamKey{ID: "t1", Key: "k1", Scopes: []string{"b"}, RateLimit: 60})

	scopes := g.KeyScopes("k1")
	if len(scopes) != 1 || scopes[0] != "b" {
		t.Errorf("replaced scopes = %v, want [b]", scopes)
	}
}

func TestRevokeKey(t *testing.T) {
	g := newTestGateway()
	g.RevokeKey("key-a")

	if err := g.ValidateAccess("key-a", "risk"); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("revoked key: want ErrKeyNotFound, got: %v", err)
	}
}

func TestKeyScopes(t *testing.T) {
	g := newTestGateway()

	scopes := g.KeyScopes("key-a")
	if len(scopes) != 2 {
		t.Fatalf("key-a scopes len = %d, want 2", len(scopes))
	}

	// Mutating returned slice must not affect gateway.
	scopes[0] = "hacked"
	if g.KeyScopes("key-a")[0] == "hacked" {
		t.Error("KeyScopes should return a copy")
	}
}

func TestKeyScopes_Unknown(t *testing.T) {
	g := NewGateway()
	if scopes := g.KeyScopes("nope"); scopes != nil {
		t.Errorf("unknown key scopes = %v, want nil", scopes)
	}
}

func TestWildcardScope(t *testing.T) {
	g := NewGateway()
	g.RegisterKey(TeamKey{
		ID: "admin", Key: "admin-key", Scopes: []string{"*"}, RateLimit: 600,
	})

	for _, svc := range []string{"risk", "graph", "network", "secure", "causal", "supply"} {
		if err := g.ValidateAccess("admin-key", svc); err != nil {
			t.Errorf("wildcard scope should allow %s, got: %v", svc, err)
		}
	}
}

func TestUsageMetering(t *testing.T) {
	g := newTestGateway()

	// Make 3 calls.
	for i := 0; i < 3; i++ {
		if err := g.ValidateAccess("key-a", "risk"); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}

	today := time.Now().UTC().Format("2006-01-02")
	if got := g.Usage("key-a", today); got != 3 {
		t.Errorf("usage = %d, want 3", got)
	}
}

func TestUsageToday(t *testing.T) {
	g := newTestGateway()
	_ = g.ValidateAccess("key-a", "risk")

	if got := g.UsageToday("key-a"); got != 1 {
		t.Errorf("UsageToday = %d, want 1", got)
	}
}

func TestUsage_UnknownKey(t *testing.T) {
	g := NewGateway()
	today := time.Now().UTC().Format("2006-01-02")
	if got := g.Usage("nope", today); got != 0 {
		t.Errorf("unknown key usage = %d, want 0", got)
	}
}

func TestUsage_DifferentDate(t *testing.T) {
	g := newTestGateway()
	_ = g.ValidateAccess("key-a", "risk")

	if got := g.Usage("key-a", "1999-01-01"); got != 0 {
		t.Errorf("usage on past date = %d, want 0", got)
	}
}

func TestRateLimitPerKey_Independent(t *testing.T) {
	g := NewGateway()
	g.RegisterKey(TeamKey{
		ID: "t1", Key: "k1", Scopes: []string{"risk"}, RateLimit: 3,
	})
	g.RegisterKey(TeamKey{
		ID: "t2", Key: "k2", Scopes: []string{"risk"}, RateLimit: 3,
	})

	// Exhaust k1's burst.
	for i := 0; i < 3; i++ {
		g.ValidateAccess("k1", "risk")
	}
	if err := g.ValidateAccess("k1", "risk"); !errors.Is(err, ErrRateLimited) {
		t.Error("k1 should be rate limited")
	}

	// k2 should still be fine.
	if err := g.ValidateAccess("k2", "risk"); err != nil {
		t.Errorf("k2 should not be affected by k1 rate limit: %v", err)
	}
}

func TestValidateAccess_TableDriven(t *testing.T) {
	g := newTestGateway()

	tests := []struct {
		name    string
		key     string
		service string
		wantErr error
	}{
		{"team-a risk allowed", "key-a", "risk", nil},
		{"team-a graph allowed", "key-a", "graph", nil},
		{"team-a network denied", "key-a", "network", ErrScopeNotAllowed},
		{"team-b network allowed", "key-b", "network", nil},
		{"team-b risk denied", "key-b", "risk", ErrScopeNotAllowed},
		{"team-b graph denied", "key-b", "graph", ErrScopeNotAllowed},
		{"unknown key", "key-x", "risk", ErrKeyNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := g.ValidateAccess(tt.key, tt.service)
			if tt.wantErr == nil {
				if err != nil {
					t.Errorf("want nil, got: %v", err)
				}
				return
			}
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("want %v, got: %v", tt.wantErr, err)
			}
		})
	}
}

func TestScopeContains(t *testing.T) {
	tests := []struct {
		scopes []string
		target string
		want   bool
	}{
		{[]string{"a", "b"}, "a", true},
		{[]string{"a", "b"}, "c", false},
		{[]string{"*"}, "anything", true},
		{nil, "a", false},
		{[]string{}, "a", false},
	}
	for _, tt := range tests {
		if got := scopeContains(tt.scopes, tt.target); got != tt.want {
			t.Errorf("scopeContains(%v, %q) = %v, want %v", tt.scopes, tt.target, got, tt.want)
		}
	}
}
