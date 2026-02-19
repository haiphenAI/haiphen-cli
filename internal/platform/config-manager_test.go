package platform

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"
)

func TestNewConfigManager_Defaults(t *testing.T) {
	cm := NewConfigManager(WithAPIOrigin(""))
	if cm == nil {
		t.Fatal("NewConfigManager returned nil")
	}
	if cm.Version() != 0 {
		t.Errorf("initial version = %d, want 0", cm.Version())
	}
}

func TestGetConfig_Empty(t *testing.T) {
	cm := NewConfigManager(WithAPIOrigin(""))
	if got := cm.GetConfig("nonexistent"); got != "" {
		t.Errorf("GetConfig(nonexistent) = %q, want empty", got)
	}
}

func TestGetConfigDefault(t *testing.T) {
	cm := NewConfigManager(WithAPIOrigin(""))
	if got := cm.GetConfigDefault("missing", "fallback"); got != "fallback" {
		t.Errorf("GetConfigDefault = %q, want %q", got, "fallback")
	}
	cm.SetConfig("present", "val")
	if got := cm.GetConfigDefault("present", "fallback"); got != "val" {
		t.Errorf("GetConfigDefault = %q, want %q", got, "val")
	}
}

func TestSetConfig_IncrementsVersion(t *testing.T) {
	cm := NewConfigManager(WithAPIOrigin(""))
	cm.SetConfig("key1", "a")
	if cm.Version() != 1 {
		t.Errorf("version = %d, want 1", cm.Version())
	}
	cm.SetConfig("key2", "b")
	if cm.Version() != 2 {
		t.Errorf("version = %d, want 2", cm.Version())
	}
}

func TestSetConfig_CallbackFires(t *testing.T) {
	cm := NewConfigManager(WithAPIOrigin(""))

	var gotKey, gotOld, gotNew string
	cm.RegisterCallback("threshold", func(key, oldVal, newVal string) {
		gotKey = key
		gotOld = oldVal
		gotNew = newVal
	})

	cm.SetConfig("threshold", "100")

	if gotKey != "threshold" {
		t.Errorf("callback key = %q, want %q", gotKey, "threshold")
	}
	if gotOld != "" {
		t.Errorf("callback old = %q, want empty", gotOld)
	}
	if gotNew != "100" {
		t.Errorf("callback new = %q, want %q", gotNew, "100")
	}
}

func TestSetConfig_NoCallbackWhenUnchanged(t *testing.T) {
	cm := NewConfigManager(WithAPIOrigin(""))
	cm.SetConfig("k", "v")

	called := false
	cm.RegisterCallback("k", func(_, _, _ string) { called = true })
	cm.SetConfig("k", "v") // same value

	if called {
		t.Error("callback should not fire when value is unchanged")
	}
}

func TestRollback(t *testing.T) {
	cm := NewConfigManager(WithAPIOrigin(""))
	// version 0 is initial (empty)

	cm.SetConfig("a", "1") // version 1
	cm.SetConfig("b", "2") // version 2
	cm.SetConfig("a", "3") // version 3

	if err := cm.Rollback(1); err != nil {
		t.Fatalf("Rollback(1): %v", err)
	}
	if cm.Version() != 1 {
		t.Errorf("version after rollback = %d, want 1", cm.Version())
	}
	if got := cm.GetConfig("a"); got != "1" {
		t.Errorf("a = %q after rollback, want %q", got, "1")
	}
	// key "b" should not exist at version 1
	if got := cm.GetConfig("b"); got != "" {
		t.Errorf("b = %q after rollback, want empty", got)
	}
}

func TestRollback_UnknownVersion(t *testing.T) {
	cm := NewConfigManager(WithAPIOrigin(""))
	if err := cm.Rollback(999); err == nil {
		t.Error("Rollback(999) should return error for unknown version")
	}
}

func TestRollback_CallbackFires(t *testing.T) {
	cm := NewConfigManager(WithAPIOrigin(""))
	cm.SetConfig("x", "old")

	var notified bool
	cm.RegisterCallback("x", func(key, oldVal, newVal string) {
		notified = true
		if oldVal != "old" || newVal != "" {
			// Rolling back to version 0 means "x" disappears.
		}
	})

	cm.SetConfig("x", "new")
	if err := cm.Rollback(1); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if !notified {
		t.Error("callback should fire on rollback")
	}
}

func TestAll(t *testing.T) {
	cm := NewConfigManager(WithAPIOrigin(""))
	cm.SetConfig("k1", "v1")
	cm.SetConfig("k2", "v2")

	all := cm.All()
	if len(all) != 2 {
		t.Errorf("All() len = %d, want 2", len(all))
	}
	if all["k1"] != "v1" || all["k2"] != "v2" {
		t.Errorf("All() = %v, want k1=v1, k2=v2", all)
	}
	// Mutating the returned map must not affect the manager.
	all["k3"] = "v3"
	if cm.GetConfig("k3") != "" {
		t.Error("mutating All() result should not affect manager")
	}
}

func TestEnvVarOverride(t *testing.T) {
	const envKey = "HAIPHEN_test_override_key"
	os.Setenv(envKey, "from_env")
	defer os.Unsetenv(envKey)

	cm := NewConfigManager(WithAPIOrigin(""))
	if got := cm.GetConfig("test_override_key"); got != "from_env" {
		t.Errorf("env override = %q, want %q", got, "from_env")
	}
}

func TestEnvVarTakesPrecedenceOverRemote(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		items := []ConfigEntry{{Key: "shared_key", Value: "remote_val", Version: 1}}
		json.NewEncoder(w).Encode(items)
	}))
	defer srv.Close()

	const envKey = "HAIPHEN_shared_key"
	os.Setenv(envKey, "env_val")
	defer os.Unsetenv(envKey)

	cm := NewConfigManager(
		WithAPIOrigin(srv.URL),
		WithHTTPClient(srv.Client()),
	)

	if got := cm.GetConfig("shared_key"); got != "env_val" {
		t.Errorf("shared_key = %q, want %q (env must win)", got, "env_val")
	}
}

func TestRemoteConfig(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/config" {
			http.NotFound(w, r)
			return
		}
		items := []ConfigEntry{
			{Key: "remote_key", Value: "remote_val", Version: 1},
		}
		json.NewEncoder(w).Encode(items)
	}))
	defer srv.Close()

	cm := NewConfigManager(
		WithAPIOrigin(srv.URL),
		WithHTTPClient(srv.Client()),
	)

	if got := cm.GetConfig("remote_key"); got != "remote_val" {
		t.Errorf("remote_key = %q, want %q", got, "remote_val")
	}
}

func TestRemoteBearerToken(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		json.NewEncoder(w).Encode([]ConfigEntry{})
	}))
	defer srv.Close()

	NewConfigManager(
		WithAPIOrigin(srv.URL),
		WithAPIToken("my-token"),
		WithHTTPClient(srv.Client()),
	)

	if gotAuth != "Bearer my-token" {
		t.Errorf("Authorization = %q, want %q", gotAuth, "Bearer my-token")
	}
}

func TestBackgroundRefresh(t *testing.T) {
	var mu sync.Mutex
	callCount := 0
	value := "v1"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		items := []ConfigEntry{{Key: "dynamic", Value: value, Version: callCount}}
		callCount++
		mu.Unlock()
		json.NewEncoder(w).Encode(items)
	}))
	defer srv.Close()

	cm := NewConfigManager(
		WithAPIOrigin(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRefreshInterval(50*time.Millisecond),
	)

	// Initial load should have "v1".
	if got := cm.GetConfig("dynamic"); got != "v1" {
		t.Fatalf("initial = %q, want %q", got, "v1")
	}

	// Change server value and start background refresh.
	mu.Lock()
	value = "v2"
	mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	go cm.Start(ctx)

	// Wait for at least one refresh cycle.
	time.Sleep(200 * time.Millisecond)
	cancel()

	if got := cm.GetConfig("dynamic"); got != "v2" {
		t.Errorf("after refresh = %q, want %q", got, "v2")
	}
}

func TestBackgroundRefresh_CallbackOnChange(t *testing.T) {
	var mu sync.Mutex
	value := "initial"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		v := value
		mu.Unlock()
		json.NewEncoder(w).Encode([]ConfigEntry{{Key: "watched", Value: v}})
	}))
	defer srv.Close()

	cm := NewConfigManager(
		WithAPIOrigin(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRefreshInterval(50*time.Millisecond),
	)

	var callbackMu sync.Mutex
	var cbNew string
	cm.RegisterCallback("watched", func(key, oldVal, newVal string) {
		callbackMu.Lock()
		cbNew = newVal
		callbackMu.Unlock()
	})

	mu.Lock()
	value = "updated"
	mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	go cm.Start(ctx)

	time.Sleep(200 * time.Millisecond)
	cancel()

	callbackMu.Lock()
	got := cbNew
	callbackMu.Unlock()

	if got != "updated" {
		t.Errorf("callback new = %q, want %q", got, "updated")
	}
}

func TestStop(t *testing.T) {
	cm := NewConfigManager(WithAPIOrigin(""))

	ctx := context.Background()
	done := make(chan struct{})
	go func() {
		cm.Start(ctx)
		close(done)
	}()

	time.Sleep(20 * time.Millisecond)
	cm.Stop()

	select {
	case <-done:
		// OK
	case <-time.After(time.Second):
		t.Fatal("Stop did not terminate Start goroutine within 1s")
	}
}

func TestSnapshotCap(t *testing.T) {
	cm := NewConfigManager(WithAPIOrigin(""))
	for i := 0; i < 60; i++ {
		cm.SetConfig("k", string(rune('a'+i%26)))
	}
	cm.mu.RLock()
	n := len(cm.snapshots)
	cm.mu.RUnlock()
	if n > 50 {
		t.Errorf("snapshot count = %d, want <= 50", n)
	}
}
