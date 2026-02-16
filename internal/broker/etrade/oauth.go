package etrade

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/haiphen/haiphen-cli/internal/util"
)

const (
	sandboxRequestTokenURL = "https://apisb.etrade.com/oauth/request_token"
	sandboxAccessTokenURL  = "https://apisb.etrade.com/oauth/access_token"
	sandboxRenewTokenURL   = "https://apisb.etrade.com/oauth/renew_access_token"
	authorizeURL           = "https://us.etrade.com/e/t/etws/authorize"
)

// OAuthTokens holds the OAuth 1.0a access tokens.
type OAuthTokens struct {
	Token       string
	TokenSecret string
	Expiry      time.Time
}

// Authorize performs the full OAuth 1.0a 3-legged flow:
// 1. Get request token
// 2. Open browser for user authorization
// 3. Receive verifier code
// 4. Exchange for access token
func Authorize(ctx context.Context, consumerKey, consumerSecret string) (*OAuthTokens, error) {
	// Step 1: Get request token.
	reqToken, reqSecret, err := getRequestToken(consumerKey, consumerSecret)
	if err != nil {
		return nil, fmt.Errorf("request token: %w", err)
	}

	// Step 2: Open browser and receive verifier.
	verifier, err := authorizeInBrowser(ctx, consumerKey, reqToken)
	if err != nil {
		return nil, fmt.Errorf("authorize: %w", err)
	}

	// Step 3: Exchange for access token.
	accessToken, accessSecret, err := getAccessToken(consumerKey, consumerSecret, reqToken, reqSecret, verifier)
	if err != nil {
		return nil, fmt.Errorf("access token: %w", err)
	}

	return &OAuthTokens{
		Token:       accessToken,
		TokenSecret: accessSecret,
		Expiry:      MidnightET(),
	}, nil
}

// IsTokenExpired checks if the token has expired (midnight US Eastern).
func IsTokenExpired(expiry string) bool {
	if expiry == "" {
		return true
	}
	t, err := time.Parse(time.RFC3339, expiry)
	if err != nil {
		return true
	}
	return time.Now().After(t)
}

// MidnightET calculates the next midnight US Eastern time.
func MidnightET() time.Time {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		loc = time.FixedZone("ET", -5*3600)
	}
	now := time.Now().In(loc)
	midnight := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, loc)
	return midnight.UTC()
}

// RenewToken renews an access token before it expires.
func RenewToken(consumerKey, consumerSecret, token, tokenSecret string) (string, string, error) {
	params := oauthBaseParams(consumerKey, token)
	signature := signRequest("GET", sandboxRenewTokenURL, params, consumerSecret, tokenSecret)
	params["oauth_signature"] = signature

	req, err := http.NewRequest("GET", sandboxRenewTokenURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Authorization", buildAuthHeader(params))

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", err
	}

	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("renew token failed (%d): %s", resp.StatusCode, string(body))
	}

	vals, err := url.ParseQuery(string(body))
	if err != nil {
		return "", "", err
	}

	return vals.Get("oauth_token"), vals.Get("oauth_token_secret"), nil
}

// getRequestToken obtains a request token from E-Trade.
func getRequestToken(consumerKey, consumerSecret string) (string, string, error) {
	params := oauthBaseParams(consumerKey, "")
	params["oauth_callback"] = "oob"

	signature := signRequest("GET", sandboxRequestTokenURL, params, consumerSecret, "")
	params["oauth_signature"] = signature

	req, err := http.NewRequest("GET", sandboxRequestTokenURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Authorization", buildAuthHeader(params))

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", err
	}

	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("request token failed (%d): %s", resp.StatusCode, string(body))
	}

	vals, err := url.ParseQuery(string(body))
	if err != nil {
		return "", "", err
	}

	return vals.Get("oauth_token"), vals.Get("oauth_token_secret"), nil
}

// authorizeInBrowser opens the E-Trade authorize page and captures the verifier code.
func authorizeInBrowser(ctx context.Context, consumerKey, requestToken string) (string, error) {
	// Start an ephemeral localhost server to show instructions + capture the verifier code.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("listen: %w", err)
	}
	defer func() { _ = ln.Close() }()

	addr := ln.Addr().(*net.TCPAddr)
	callbackURL := fmt.Sprintf("http://127.0.0.1:%d/callback", addr.Port)

	// E-Trade authorize URL.
	authURL := fmt.Sprintf("%s?key=%s&token=%s", authorizeURL, url.QueryEscape(consumerKey), url.QueryEscape(requestToken))

	mux := http.NewServeMux()
	verifierCh := make(chan string, 1)

	// Callback page: user pastes the verifier code here.
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "GET":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(verifierFormHTML(addr.Port)))
		case "POST":
			var body struct {
				Verifier string `json:"verifier"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Verifier == "" {
				http.Error(w, `{"error":"missing verifier"}`, http.StatusBadRequest)
				return
			}
			select {
			case verifierCh <- strings.TrimSpace(body.Verifier):
			default:
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		if srvErr := srv.Serve(ln); srvErr != nil && !errors.Is(srvErr, http.ErrServerClosed) {
			log.Printf("[etrade-oauth] server error: %v", srvErr)
		}
	}()

	// Open the E-Trade authorize page first.
	if err := util.OpenBrowser(authURL); err != nil {
		_ = srv.Shutdown(context.Background())
		return "", fmt.Errorf("open browser for E-Trade authorization: %w", err)
	}

	// Then open the callback page where the user will paste the code.
	time.Sleep(500 * time.Millisecond)
	_ = util.OpenBrowser(callbackURL)

	var verifier string
	select {
	case verifier = <-verifierCh:
	case <-ctx.Done():
		_ = srv.Shutdown(context.Background())
		return "", ctx.Err()
	case <-time.After(5 * time.Minute):
		_ = srv.Shutdown(context.Background())
		return "", errors.New("authorization timed out after 5 minutes")
	}

	shCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = srv.Shutdown(shCtx)

	return verifier, nil
}

// getAccessToken exchanges the request token + verifier for an access token.
func getAccessToken(consumerKey, consumerSecret, reqToken, reqSecret, verifier string) (string, string, error) {
	params := oauthBaseParams(consumerKey, reqToken)
	params["oauth_verifier"] = verifier

	signature := signRequest("GET", sandboxAccessTokenURL, params, consumerSecret, reqSecret)
	params["oauth_signature"] = signature

	req, err := http.NewRequest("GET", sandboxAccessTokenURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Authorization", buildAuthHeader(params))

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", err
	}

	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("access token failed (%d): %s", resp.StatusCode, string(body))
	}

	vals, err := url.ParseQuery(string(body))
	if err != nil {
		return "", "", err
	}

	return vals.Get("oauth_token"), vals.Get("oauth_token_secret"), nil
}

// --- OAuth 1.0a signing helpers ---

func oauthBaseParams(consumerKey, token string) map[string]string {
	params := map[string]string{
		"oauth_consumer_key":     consumerKey,
		"oauth_signature_method": "HMAC-SHA1",
		"oauth_timestamp":        strconv.FormatInt(time.Now().Unix(), 10),
		"oauth_nonce":            generateNonce(),
		"oauth_version":          "1.0",
	}
	if token != "" {
		params["oauth_token"] = token
	}
	return params
}

func signRequest(method, baseURL string, params map[string]string, consumerSecret, tokenSecret string) string {
	// Sort parameters.
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	// Build parameter string.
	var pairs []string
	for _, k := range keys {
		pairs = append(pairs, url.QueryEscape(k)+"="+url.QueryEscape(params[k]))
	}
	paramStr := strings.Join(pairs, "&")

	// Build base string.
	baseStr := strings.ToUpper(method) + "&" + url.QueryEscape(baseURL) + "&" + url.QueryEscape(paramStr)

	// Sign with HMAC-SHA1.
	sigKey := url.QueryEscape(consumerSecret) + "&" + url.QueryEscape(tokenSecret)
	mac := hmac.New(sha1.New, []byte(sigKey))
	mac.Write([]byte(baseStr))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func buildAuthHeader(params map[string]string) string {
	var parts []string
	for k, v := range params {
		parts = append(parts, fmt.Sprintf(`%s="%s"`, url.QueryEscape(k), url.QueryEscape(v)))
	}
	sort.Strings(parts)
	return "OAuth " + strings.Join(parts, ", ")
}

func generateNonce() string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, 32)
	for i := range b {
		b[i] = chars[rand.Intn(len(chars))]
	}
	return string(b)
}

// verifierFormHTML returns the HTML page shown to collect the E-Trade verifier code.
func verifierFormHTML(port int) string {
	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Haiphen — E-Trade Authorization</title>
<style>
*{box-sizing:border-box;margin:0;padding:0}
body{font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;background:#0b1220;color:#e2e8f0;display:flex;align-items:center;justify-content:center;min-height:100vh}
.card{background:#1a2332;border:1px solid #2d3748;border-radius:12px;padding:40px;max-width:480px;width:100%%;box-shadow:0 8px 32px rgba(0,0,0,.4)}
h1{font-size:20px;margin-bottom:4px;color:#fff}
.subtitle{color:#8892a4;font-size:14px;margin-bottom:28px}
.steps{background:rgba(90,155,212,.08);border:1px solid rgba(90,155,212,.2);border-radius:8px;padding:16px;margin-bottom:24px;font-size:13px;line-height:1.8}
.steps li{margin-left:16px;color:#a0aec0}
label{display:block;font-size:13px;color:#a0aec0;margin-bottom:6px;font-weight:500}
input{width:100%%;padding:10px 14px;background:#0b1220;border:1px solid #2d3748;border-radius:8px;color:#e2e8f0;font-size:15px;margin-bottom:18px;outline:none;font-family:monospace;text-align:center;letter-spacing:2px}
input:focus{border-color:#5A9BD4;box-shadow:0 0 0 2px rgba(90,155,212,.25)}
button{width:100%%;padding:12px;background:#5A9BD4;color:#fff;border:none;border-radius:8px;font-size:15px;font-weight:600;cursor:pointer;transition:background .15s}
button:hover{background:#4a8bc4}
button:disabled{opacity:.6;cursor:not-allowed}
.security{margin-top:20px;padding:12px;background:rgba(16,185,129,.08);border:1px solid rgba(16,185,129,.2);border-radius:8px;font-size:12px;color:#10B981;text-align:center}
.success{text-align:center;padding:40px 0}
.success h2{color:#10B981;margin-bottom:8px}
.success p{color:#8892a4;font-size:14px}
.logo{text-align:center;margin-bottom:24px;font-size:28px;letter-spacing:2px;color:#5A9BD4;font-weight:700}
</style>
</head>
<body>
<div class="card" id="form-card">
  <div class="logo">HAIPHEN</div>
  <h1>Authorize E-Trade</h1>
  <p class="subtitle">Complete the authorization in the E-Trade tab, then paste the code below</p>
  <ol class="steps">
    <li>Log in to E-Trade in the other browser tab</li>
    <li>Click "Accept" to authorize Haiphen</li>
    <li>Copy the verification code displayed</li>
    <li>Paste it below and click "Authorize"</li>
  </ol>
  <form id="auth-form" autocomplete="off">
    <label for="verifier">Verification Code</label>
    <input type="text" id="verifier" name="verifier" placeholder="Enter code from E-Trade" required autofocus>
    <button type="submit" id="submit-btn">Authorize</button>
  </form>
  <div class="security">Code is sent only to your local CLI on 127.0.0.1:%d</div>
</div>
<div class="card success" id="success-card" style="display:none">
  <div class="logo">HAIPHEN</div>
  <h2>Authorization complete</h2>
  <p>You can close this tab and return to your terminal.</p>
</div>
<script>
document.getElementById("auth-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const btn = document.getElementById("submit-btn");
  btn.disabled = true;
  btn.textContent = "Authorizing...";
  try {
    const res = await fetch("/callback", {
      method: "POST",
      headers: {"Content-Type": "application/json"},
      body: JSON.stringify({
        verifier: document.getElementById("verifier").value.trim()
      })
    });
    if (res.ok) {
      document.getElementById("form-card").style.display = "none";
      document.getElementById("success-card").style.display = "block";
    } else {
      btn.disabled = false;
      btn.textContent = "Authorize";
      alert("Failed to send code. Please try again.");
    }
  } catch (err) {
    btn.disabled = false;
    btn.textContent = "Authorize";
    alert("Connection error: " + err.message);
  }
});
</script>
</body>
</html>`, port)
}
