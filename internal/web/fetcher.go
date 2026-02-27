package web

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// FetchAndExtractText fetches a URL and returns the page title and cleaned body text.
// Uses only standard library — no external dependencies.
func FetchAndExtractText(url string) (title string, body string, err error) {
	client := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", "", fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")

	resp, err := client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("fetch: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20)) // 1 MB cap
	if err != nil {
		return "", "", fmt.Errorf("read body: %w", err)
	}

	html := string(raw)
	title = extractTitle(html)
	body = stripHTML(html)

	// Truncate to 5000 chars to keep prospect_context.json lean
	if len(body) > 5000 {
		body = body[:5000]
	}
	return title, body, nil
}

var (
	reTitle      = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reScript     = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`)
	reStyle      = regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`)
	reNoscript   = regexp.MustCompile(`(?is)<noscript[^>]*>.*?</noscript>`)
	reTags       = regexp.MustCompile(`<[^>]+>`)
	reSpaces     = regexp.MustCompile(`\s+`)
)

func extractTitle(html string) string {
	m := reTitle.FindStringSubmatch(html)
	if len(m) > 1 {
		return strings.TrimSpace(decodeEntities(m[1]))
	}
	return ""
}

func stripHTML(html string) string {
	// Remove script, style, noscript blocks
	s := reScript.ReplaceAllString(html, " ")
	s = reStyle.ReplaceAllString(s, " ")
	s = reNoscript.ReplaceAllString(s, " ")
	// Remove all remaining tags
	s = reTags.ReplaceAllString(s, " ")
	// Decode common HTML entities
	s = decodeEntities(s)
	// Collapse whitespace
	s = reSpaces.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func decodeEntities(s string) string {
	r := strings.NewReplacer(
		"&amp;", "&",
		"&lt;", "<",
		"&gt;", ">",
		"&nbsp;", " ",
		"&quot;", `"`,
		"&#39;", "'",
		"&#x27;", "'",
		"&apos;", "'",
	)
	return r.Replace(s)
}
