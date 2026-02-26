package notify

import (
	"testing"
)

func TestSend_NoPanic(t *testing.T) {
	// Send should never panic, even if the platform tool is missing.
	// We don't assert success because CI may not have osascript/notify-send.
	_ = Send("test title", "test body")
}

func TestEscapeAS(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"hello", "hello"},
		{`say "hi"`, `say \"hi\"`},
		{`back\slash`, `back\\slash`},
	}
	for _, tt := range tests {
		got := escapeAS(tt.in)
		if got != tt.want {
			t.Errorf("escapeAS(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
