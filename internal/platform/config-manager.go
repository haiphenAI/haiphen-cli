package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// ConfigEntry represents a single configuration key-value pair with metadata.
type ConfigEntry struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Version int    `json:"version"`
}

// ConfigCallback is invoked when a watched key changes value.
type ConfigCallback func(key, oldValue, newValue string)

// configSnapshot stores a full point-in-time copy for rollback.
type configSnapshot struct {
	version int
	entries map[string]string
}

// ConfigManager provides DB-backed runtime configuration with env var
// overrides, hot reload, versioning, and rollback.
type ConfigManager struct {
	mu        sync.RWMutex
	entries   map[string]string
	version   int
	snapshots []configSnapshot

	callbacks map[string][]ConfigCallback

	apiOrigin  string
	apiToken   string
	envPrefix  string
	httpClient *http.Client

	refreshInterval time.Duration
	cancel          context.CancelFunc
}

// ConfigManagerOption configures a ConfigManager at construction time.
type ConfigManagerOption func(*ConfigManager)

// WithAPIOrigin sets the base URL for the D1-backed config API.
func WithAPIOrigin(origin string) ConfigManagerOption {
	return func(cm *ConfigManager) { cm.apiOrigin = origin }
}

// WithAPIToken sets the bearer token used when fetching remote config.
func WithAPIToken(token string) ConfigManagerOption {
	return func(cm *ConfigManager) { cm.apiToken = token }
}

// WithEnvPrefix sets the prefix scanned for env var overrides (default "HAIPHEN_").
func WithEnvPrefix(prefix string) ConfigManagerOption {
	return func(cm *ConfigManager) { cm.envPrefix = prefix }
}

// WithRefreshInterval overrides the default 60-second refresh interval.
func WithRefreshInterval(d time.Duration) ConfigManagerOption {
	return func(cm *ConfigManager) { cm.refreshInterval = d }
}

// WithHTTPClient provides a custom HTTP client (useful for testing).
func WithHTTPClient(c *http.Client) ConfigManagerOption {
	return func(cm *ConfigManager) { cm.httpClient = c }
}

// NewConfigManager creates a ConfigManager and performs the initial load.
func NewConfigManager(opts ...ConfigManagerOption) *ConfigManager {
	cm := &ConfigManager{
		entries:         make(map[string]string),
		callbacks:       make(map[string][]ConfigCallback),
		envPrefix:       "HAIPHEN_",
		apiOrigin:       "https://api.haiphen.io",
		httpClient:      &http.Client{Timeout: 10 * time.Second},
		refreshInterval: 60 * time.Second,
	}
	for _, o := range opts {
		o(cm)
	}

	// Initial load: env vars first, then remote (remote values do NOT
	// override env vars -- env vars always win).
	cm.loadEnv()
	cm.loadRemote()
	cm.snapshot()

	return cm
}

// GetConfig returns the current value for key, or empty string if not set.
func (cm *ConfigManager) GetConfig(key string) string {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	return cm.entries[key]
}

// GetConfigDefault returns the value for key, falling back to def.
func (cm *ConfigManager) GetConfigDefault(key, def string) string {
	v := cm.GetConfig(key)
	if v == "" {
		return def
	}
	return v
}

// SetConfig sets a key locally (does NOT persist to remote).
func (cm *ConfigManager) SetConfig(key, value string) {
	cm.mu.Lock()
	old := cm.entries[key]
	cm.entries[key] = value
	cm.version++
	cm.snapshot()
	cbs := cm.callbacks[key]
	cm.mu.Unlock()

	if old != value {
		for _, cb := range cbs {
			cb(key, old, value)
		}
	}
}

// RegisterCallback registers fn to be called when key changes.
func (cm *ConfigManager) RegisterCallback(key string, fn ConfigCallback) {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	cm.callbacks[key] = append(cm.callbacks[key], fn)
}

// Version returns the current config version counter.
func (cm *ConfigManager) Version() int {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	return cm.version
}

// Rollback restores config state to the given version. Returns an error if
// the version is not found in the snapshot history.
func (cm *ConfigManager) Rollback(version int) error {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	for _, snap := range cm.snapshots {
		if snap.version == version {
			// Compute diffs for callbacks.
			diffs := make(map[string][2]string) // key -> [old, new]
			for k, v := range snap.entries {
				if cm.entries[k] != v {
					diffs[k] = [2]string{cm.entries[k], v}
				}
			}
			// Keys that existed but are absent in snapshot.
			for k, v := range cm.entries {
				if _, ok := snap.entries[k]; !ok {
					diffs[k] = [2]string{v, ""}
				}
			}

			cm.entries = make(map[string]string, len(snap.entries))
			for k, v := range snap.entries {
				cm.entries[k] = v
			}
			cm.version = snap.version

			// Fire callbacks outside the write-locked section by collecting
			// the callback list under the lock. We release the lock via a
			// deferred approach below.
			type notification struct {
				key      string
				old, new string
				cbs      []ConfigCallback
			}
			var notifications []notification
			for k, pair := range diffs {
				if cbs, ok := cm.callbacks[k]; ok && len(cbs) > 0 {
					notifications = append(notifications, notification{
						key: k, old: pair[0], new: pair[1],
						cbs: append([]ConfigCallback(nil), cbs...),
					})
				}
			}
			cm.mu.Unlock()

			for _, n := range notifications {
				for _, cb := range n.cbs {
					cb(n.key, n.old, n.new)
				}
			}

			// Re-lock so the deferred Unlock in the caller is valid.
			cm.mu.Lock()
			return nil
		}
	}
	return fmt.Errorf("config version %d not found", version)
}

// Start begins background refresh. It blocks until ctx is cancelled.
func (cm *ConfigManager) Start(ctx context.Context) {
	ctx, cm.cancel = context.WithCancel(ctx)
	t := time.NewTicker(cm.refreshInterval)
	defer t.Stop()

	for {
		select {
		case <-t.C:
			cm.refresh()
		case <-ctx.Done():
			return
		}
	}
}

// Stop cancels the background refresh goroutine.
func (cm *ConfigManager) Stop() {
	if cm.cancel != nil {
		cm.cancel()
	}
}

// All returns a copy of the current config map.
func (cm *ConfigManager) All() map[string]string {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	out := make(map[string]string, len(cm.entries))
	for k, v := range cm.entries {
		out[k] = v
	}
	return out
}

// ---------- internal ----------

// loadEnv scans environment variables with the configured prefix.
func (cm *ConfigManager) loadEnv() {
	prefix := cm.envPrefix
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, prefix) {
			continue
		}
		parts := strings.SplitN(e, "=", 2)
		if len(parts) != 2 {
			continue
		}
		// Strip prefix and lower-case the key for uniform lookup.
		key := strings.ToLower(strings.TrimPrefix(parts[0], prefix))
		cm.entries[key] = parts[1]
	}
}

// loadRemote fetches config from api.haiphen.io/v1/config. Env vars
// take precedence, so remote values only fill keys not already set.
func (cm *ConfigManager) loadRemote() {
	if cm.apiOrigin == "" {
		return
	}
	url := cm.apiOrigin + "/v1/config"
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		log.Printf("[config-manager] build request: %v", err)
		return
	}
	if cm.apiToken != "" {
		req.Header.Set("Authorization", "Bearer "+cm.apiToken)
	}

	resp, err := cm.httpClient.Do(req)
	if err != nil {
		log.Printf("[config-manager] fetch remote config: %v", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return
	}

	var items []ConfigEntry
	if err := json.Unmarshal(body, &items); err != nil {
		log.Printf("[config-manager] decode remote config: %v", err)
		return
	}

	for _, item := range items {
		// Env vars always win -- only set if key absent.
		if _, exists := cm.entries[item.Key]; !exists {
			cm.entries[item.Key] = item.Value
		}
	}
}

// refresh reloads remote config and fires callbacks for changes.
func (cm *ConfigManager) refresh() {
	// Fetch remote entries into a temporary map.
	remote := make(map[string]string)
	if cm.apiOrigin != "" {
		url := cm.apiOrigin + "/v1/config"
		req, err := http.NewRequest("GET", url, nil)
		if err != nil {
			return
		}
		if cm.apiToken != "" {
			req.Header.Set("Authorization", "Bearer "+cm.apiToken)
		}

		resp, err := cm.httpClient.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode == http.StatusOK {
			body, err := io.ReadAll(resp.Body)
			if err == nil {
				var items []ConfigEntry
				if json.Unmarshal(body, &items) == nil {
					for _, item := range items {
						remote[item.Key] = item.Value
					}
				}
			}
		}
	}

	// Re-read env vars (they always win).
	envOverrides := make(map[string]string)
	prefix := cm.envPrefix
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, prefix) {
			continue
		}
		parts := strings.SplitN(e, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.ToLower(strings.TrimPrefix(parts[0], prefix))
		envOverrides[key] = parts[1]
	}

	// Merge: start from remote, overlay env.
	merged := make(map[string]string, len(remote)+len(envOverrides))
	for k, v := range remote {
		merged[k] = v
	}
	for k, v := range envOverrides {
		merged[k] = v
	}

	cm.mu.Lock()
	// Detect changes.
	type change struct {
		key      string
		old, new string
	}
	var changes []change
	for k, v := range merged {
		if cm.entries[k] != v {
			changes = append(changes, change{key: k, old: cm.entries[k], new: v})
		}
	}
	// Keys removed remotely (but not env-locked).
	for k, v := range cm.entries {
		if _, ok := merged[k]; !ok {
			changes = append(changes, change{key: k, old: v, new: ""})
		}
	}

	if len(changes) > 0 {
		cm.entries = merged
		cm.version++
		cm.snapshot()
	}

	// Collect callbacks under lock.
	type notification struct {
		cbs      []ConfigCallback
		key      string
		old, new string
	}
	var notifications []notification
	for _, ch := range changes {
		if cbs, ok := cm.callbacks[ch.key]; ok && len(cbs) > 0 {
			notifications = append(notifications, notification{
				cbs: append([]ConfigCallback(nil), cbs...),
				key: ch.key, old: ch.old, new: ch.new,
			})
		}
	}
	cm.mu.Unlock()

	for _, n := range notifications {
		for _, cb := range n.cbs {
			cb(n.key, n.old, n.new)
		}
	}
}

// snapshot records the current state for rollback. Must be called with mu held.
func (cm *ConfigManager) snapshot() {
	cp := make(map[string]string, len(cm.entries))
	for k, v := range cm.entries {
		cp[k] = v
	}
	cm.snapshots = append(cm.snapshots, configSnapshot{
		version: cm.version,
		entries: cp,
	})
	// Keep at most 50 snapshots.
	if len(cm.snapshots) > 50 {
		cm.snapshots = cm.snapshots[len(cm.snapshots)-50:]
	}
}
