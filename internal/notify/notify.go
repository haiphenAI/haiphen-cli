package notify

import (
	"os/exec"
	"runtime"
)

// Send dispatches a desktop notification. It is a no-op on unsupported platforms.
func Send(title, body string) error {
	switch runtime.GOOS {
	case "darwin":
		script := `display notification "` + escapeAS(body) + `" with title "` + escapeAS(title) + `" sound name "default"`
		return exec.Command("osascript", "-e", script).Run()
	case "linux":
		return exec.Command("notify-send", title, body).Run()
	default:
		return nil
	}
}

// escapeAS escapes a string for AppleScript double-quoted strings.
func escapeAS(s string) string {
	var out []byte
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			out = append(out, '\\', '"')
		case '\\':
			out = append(out, '\\', '\\')
		default:
			out = append(out, s[i])
		}
	}
	return string(out)
}
