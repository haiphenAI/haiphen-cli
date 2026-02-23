package signal

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// ConnectSSE connects to the SSE endpoint and dispatches events via handler.
// It reconnects on EOF with exponential backoff until ctx is cancelled.
func ConnectSSE(ctx context.Context, apiOrigin, token string, handler func(eventType string, data []byte)) error {
	backoff := time.Second
	maxBackoff := 2 * time.Minute

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		err := readSSEStream(ctx, apiOrigin, token, handler)
		if ctx.Err() != nil {
			return nil
		}

		LogJSON("warn", "SSE disconnected", map[string]interface{}{
			"error":   fmt.Sprintf("%v", err),
			"backoff": backoff.String(),
		})

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(backoff):
		}

		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

func readSSEStream(ctx context.Context, apiOrigin, token string, handler func(eventType string, data []byte)) error {
	url := strings.TrimRight(apiOrigin, "/") + "/v1/signal/events"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Cache-Control", "no-cache")

	client := &http.Client{Timeout: 0} // no timeout for streaming
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	// Parse SSE protocol: event: lines set type, data: lines accumulate, blank line dispatches
	scanner := bufio.NewScanner(resp.Body)
	var eventType string
	var dataBuf strings.Builder

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		line := scanner.Text()

		if line == "" {
			// Blank line = dispatch event
			if dataBuf.Len() > 0 {
				if eventType == "" {
					eventType = "message"
				}
				handler(eventType, []byte(dataBuf.String()))
				eventType = ""
				dataBuf.Reset()
			}
			continue
		}

		if strings.HasPrefix(line, "event:") {
			eventType = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		} else if strings.HasPrefix(line, "data:") {
			data := strings.TrimPrefix(line, "data:")
			data = strings.TrimPrefix(data, " ")
			if dataBuf.Len() > 0 {
				dataBuf.WriteByte('\n')
			}
			dataBuf.WriteString(data)
		}
		// Ignore other fields (id:, retry:, comments)
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read: %w", err)
	}

	return fmt.Errorf("stream ended")
}
