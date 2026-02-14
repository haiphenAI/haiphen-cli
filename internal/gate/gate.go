package gate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/haiphen/haiphen-cli/internal/util"
)

type gateRequest struct {
	Command string `json:"command"`
	Bucket  string `json:"bucket"`
}

type gateResponse struct {
	Allowed    bool   `json:"allowed"`
	Remaining  int    `json:"remaining"`
	Limit      int    `json:"limit"`
	Reason     string `json:"reason,omitempty"`
	UpgradeURL string `json:"upgrade_url,omitempty"`
}

// Check calls POST /v1/cli/gate and returns nil if allowed.
// Fail-open: network errors, timeouts, and non-JSON responses return nil.
func Check(apiOrigin, token, command, bucket string) error {
	body, err := json.Marshal(gateRequest{Command: command, Bucket: bucket})
	if err != nil {
		return nil // fail-open
	}

	req, err := http.NewRequest(http.MethodPost, apiOrigin+"/v1/cli/gate", bytes.NewReader(body))
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil // fail-open on network error
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		return fmt.Errorf("Session expired or invalid.\n  Run: haiphen login --force")
	}

	if resp.StatusCode != http.StatusOK {
		return nil // fail-open on unexpected status
	}

	var gr gateResponse
	if err := json.NewDecoder(resp.Body).Decode(&gr); err != nil {
		return nil // fail-open on decode error
	}

	if gr.Allowed {
		return nil
	}

	return formatGateError(gr.Reason, gr.UpgradeURL)
}

func formatGateError(reason, upgradeURL string) error {
	switch reason {
	case "quota_exceeded":
		msg := "Daily usage quota exceeded for this command.\n  Upgrade to Pro for unlimited access."
		if upgradeURL != "" {
			msg += fmt.Sprintf("\n  %s", upgradeURL)
			_ = util.OpenBrowser(upgradeURL)
		}
		return fmt.Errorf("%s", msg)
	default:
		msg := "Command blocked by server"
		if reason != "" {
			msg += ": " + reason
		}
		if upgradeURL != "" {
			msg += fmt.Sprintf("\n  %s", upgradeURL)
			_ = util.OpenBrowser(upgradeURL)
		}
		return fmt.Errorf("%s", msg)
	}
}
