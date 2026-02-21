package util

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

var serviceClient = &http.Client{Timeout: 90 * time.Second}

// Version is set from main via ldflags. "dev" skips API version enforcement.
var Version = "dev"

// ServiceGet performs an authenticated GET request to a service endpoint.
func ServiceGet(ctx context.Context, origin, path, token string) ([]byte, error) {
	url := strings.TrimRight(origin, "/") + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-store")
	req.Header.Set("X-Haiphen-Gateway", "local-cli")
	req.Header.Set("X-Client-Version", Version)

	resp, err := serviceClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode == 426 {
		fmt.Fprintf(os.Stderr, "\nYour CLI (v%s) is no longer supported. Upgrade: brew upgrade haiphen\n\n", Version)
		return nil, fmt.Errorf("upgrade required: %s", strings.TrimSpace(string(body)))
	}
	if latest := resp.Header.Get("X-Upgrade-Available"); latest != "" {
		fmt.Fprintf(os.Stderr, "Update available: %s -> %s (brew upgrade haiphen)\n", Version, latest)
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("unauthorized (%d); run `haiphen login --force`", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("api error (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	return body, nil
}

// ServicePost performs an authenticated POST request with a JSON body.
func ServicePost(ctx context.Context, origin, path, token string, payload any) ([]byte, error) {
	url := strings.TrimRight(origin, "/") + path

	var bodyReader io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("marshal body: %w", err)
		}
		bodyReader = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-store")
	req.Header.Set("X-Haiphen-Gateway", "local-cli")
	req.Header.Set("X-Client-Version", Version)

	resp, err := serviceClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode == 426 {
		fmt.Fprintf(os.Stderr, "\nYour CLI (v%s) is no longer supported. Upgrade: brew upgrade haiphen\n\n", Version)
		return nil, fmt.Errorf("upgrade required: %s", strings.TrimSpace(string(body)))
	}
	if latest := resp.Header.Get("X-Upgrade-Available"); latest != "" {
		fmt.Fprintf(os.Stderr, "Update available: %s -> %s (brew upgrade haiphen)\n", Version, latest)
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("unauthorized (%d); run `haiphen login --force`", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("api error (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	return body, nil
}

// ServicePut performs an authenticated PUT request with a JSON body.
func ServicePut(ctx context.Context, origin, path, token string, payload any) ([]byte, error) {
	url := strings.TrimRight(origin, "/") + path

	var bodyReader io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("marshal body: %w", err)
		}
		bodyReader = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-store")
	req.Header.Set("X-Haiphen-Gateway", "local-cli")
	req.Header.Set("X-Client-Version", Version)

	resp, err := serviceClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode == 426 {
		fmt.Fprintf(os.Stderr, "\nYour CLI (v%s) is no longer supported. Upgrade: brew upgrade haiphen\n\n", Version)
		return nil, fmt.Errorf("upgrade required: %s", strings.TrimSpace(string(body)))
	}
	if latest := resp.Header.Get("X-Upgrade-Available"); latest != "" {
		fmt.Fprintf(os.Stderr, "Update available: %s -> %s (brew upgrade haiphen)\n", Version, latest)
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("unauthorized (%d); run `haiphen login --force`", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("api error (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	return body, nil
}

// ServiceDelete performs an authenticated DELETE request.
func ServiceDelete(ctx context.Context, origin, path, token string) ([]byte, error) {
	url := strings.TrimRight(origin, "/") + path
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-store")
	req.Header.Set("X-Haiphen-Gateway", "local-cli")
	req.Header.Set("X-Client-Version", Version)

	resp, err := serviceClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode == 426 {
		fmt.Fprintf(os.Stderr, "\nYour CLI (v%s) is no longer supported. Upgrade: brew upgrade haiphen\n\n", Version)
		return nil, fmt.Errorf("upgrade required: %s", strings.TrimSpace(string(body)))
	}
	if latest := resp.Header.Get("X-Upgrade-Available"); latest != "" {
		fmt.Fprintf(os.Stderr, "Update available: %s -> %s (brew upgrade haiphen)\n", Version, latest)
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("unauthorized (%d); run `haiphen login --force`", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("api error (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	return body, nil
}

// RunCommand executes an external command and returns any error.
func RunCommand(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
