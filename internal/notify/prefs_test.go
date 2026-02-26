package notify

import (
	"testing"
)

func TestDefaultPrefs(t *testing.T) {
	p := DefaultPrefs()
	if p.Volume != "high" {
		t.Errorf("DefaultPrefs().Volume = %q, want %q", p.Volume, "high")
	}
	if p.CooldownSeconds != 300 {
		t.Errorf("DefaultPrefs().CooldownSeconds = %d, want 300", p.CooldownSeconds)
	}
	if p.AutomationMode != "notify_only" {
		t.Errorf("DefaultPrefs().AutomationMode = %q, want %q", p.AutomationMode, "notify_only")
	}
}

func TestShouldNotify(t *testing.T) {
	tests := []struct {
		volume    string
		eventType string
		want      bool
	}{
		// high passes everything known
		{"high", "order_failed", true},
		{"high", "entry_triggered", true},
		{"high", "cooldown_blocked", true},

		// medium passes critical + important, not routine
		{"medium", "order_failed", true},
		{"medium", "entry_triggered", true},
		{"medium", "cooldown_blocked", false},

		// low passes only critical
		{"low", "order_failed", true},
		{"low", "entry_triggered", false},
		{"low", "cooldown_blocked", false},

		// off passes nothing
		{"off", "order_failed", false},

		// unknown event types are never notified
		{"high", "unknown_event", false},
	}

	for _, tt := range tests {
		p := &Prefs{Volume: tt.volume}
		got := ShouldNotify(p, tt.eventType)
		if got != tt.want {
			t.Errorf("ShouldNotify(volume=%q, event=%q) = %v, want %v",
				tt.volume, tt.eventType, got, tt.want)
		}
	}

	// nil prefs => false
	if ShouldNotify(nil, "order_failed") {
		t.Error("ShouldNotify(nil, ...) should be false")
	}
}

func TestIsQuietHours(t *testing.T) {
	// nil bounds => not quiet
	if IsQuietHours(nil, nil) {
		t.Error("IsQuietHours(nil, nil) should be false")
	}

	start := "22:00"
	if IsQuietHours(&start, nil) {
		t.Error("IsQuietHours(start, nil) should be false")
	}
}

func TestParseHHMM(t *testing.T) {
	tests := []struct {
		in   string
		want int
		ok   bool
	}{
		{"00:00", 0, true},
		{"23:59", 23*60 + 59, true},
		{"12:30", 12*60 + 30, true},
		{"25:00", 0, false},
		{"12:61", 0, false},
		{"abc", 0, false},
		{"1:00", 0, false}, // too short
	}
	for _, tt := range tests {
		got, ok := parseHHMM(tt.in)
		if ok != tt.ok || (ok && got != tt.want) {
			t.Errorf("parseHHMM(%q) = (%d, %v), want (%d, %v)", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}
