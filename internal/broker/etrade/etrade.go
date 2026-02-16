package etrade

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"github.com/haiphen/haiphen-cli/internal/broker"
	"github.com/haiphen/haiphen-cli/internal/brokerstore"
)

const (
	// SandboxBaseURL is the E-Trade sandbox API endpoint.
	SandboxBaseURL = "https://apisb.etrade.com"
)

func init() {
	broker.Register("etrade", func(apiKey, apiSecret string) broker.Broker {
		return NewClient(apiKey, apiSecret)
	})
}

// Client implements broker.Broker for E-Trade (sandbox).
type Client struct {
	consumerKey    string
	consumerSecret string
	accessToken    string
	accessSecret   string
	baseURL        string
	httpClient     *http.Client
	limiter        *rate.Limiter
	accountIDKey   string // E-Trade's opaque account key
	profile        string // for persisting refreshed tokens
}

// NewClient creates a new E-Trade sandbox client.
func NewClient(consumerKey, consumerSecret string) *Client {
	return &Client{
		consumerKey:    consumerKey,
		consumerSecret: consumerSecret,
		baseURL:        SandboxBaseURL,
		httpClient:     &http.Client{Timeout: 30 * time.Second},
		limiter:        rate.NewLimiter(rate.Limit(4), 8), // 4 req/sec (E-Trade limit)
	}
}

func (c *Client) Name() string { return "etrade" }

// SetProfile sets the config profile for token persistence.
func (c *Client) SetProfile(profile string) {
	c.profile = profile
}

// Connect loads stored OAuth tokens, renews if needed, or runs browser flow.
func (c *Client) Connect(ctx context.Context) error {
	// Try to load existing OAuth tokens from the broker store.
	if c.profile != "" {
		bs, err := brokerstore.New(c.profile)
		if err == nil {
			creds, err := bs.Load("etrade")
			if err == nil && creds != nil && creds.OAuthToken != "" {
				if !IsTokenExpired(creds.OAuthExpiry) {
					c.accessToken = creds.OAuthToken
					c.accessSecret = creds.OAuthTokenSecret
					c.accountIDKey = creds.AccountID

					// Try to renew if within 2 hours of expiry.
					if c.shouldRenew(creds.OAuthExpiry) {
						if newToken, newSecret, err := RenewToken(c.consumerKey, c.consumerSecret, c.accessToken, c.accessSecret); err == nil {
							c.accessToken = newToken
							c.accessSecret = newSecret
							c.persistTokens()
						}
					}

					// Validate connection.
					if _, err := c.listAccounts(ctx); err == nil {
						return nil
					}
					// Tokens invalid, fall through to re-auth.
				}
			}
		}
	}

	// No valid tokens — run OAuth browser flow.
	if c.accessToken == "" {
		tokens, err := Authorize(ctx, c.consumerKey, c.consumerSecret)
		if err != nil {
			return fmt.Errorf("etrade oauth: %w", err)
		}
		c.accessToken = tokens.Token
		c.accessSecret = tokens.TokenSecret
	}

	// Find the first account.
	accounts, err := c.listAccounts(ctx)
	if err != nil {
		return fmt.Errorf("etrade connect: %w", err)
	}
	if len(accounts) == 0 {
		return fmt.Errorf("etrade: no accounts found")
	}
	c.accountIDKey = accounts[0].AccountIDKey

	// Persist tokens.
	c.persistTokens()

	return nil
}

func (c *Client) GetAccount(ctx context.Context) (*broker.Account, error) {
	accounts, err := c.listAccounts(ctx)
	if err != nil {
		return nil, err
	}
	if len(accounts) == 0 {
		return nil, fmt.Errorf("etrade: no accounts found")
	}

	// Find matching account or use first.
	var acct *etradeAccount
	for i := range accounts {
		if accounts[i].AccountIDKey == c.accountIDKey {
			acct = &accounts[i]
			break
		}
	}
	if acct == nil {
		acct = &accounts[0]
		c.accountIDKey = acct.AccountIDKey
	}

	bal, _ := c.getBalance(ctx)

	return acct.toBrokerAccount(bal), nil
}

func (c *Client) GetPositions(ctx context.Context) ([]broker.Position, error) {
	var resp etradePortfolioResponse
	path := fmt.Sprintf("/v1/accounts/%s/portfolio", c.accountIDKey)
	if err := c.doJSON(ctx, "GET", path, nil, &resp); err != nil {
		// E-Trade returns error when no positions; treat as empty.
		if strings.Contains(err.Error(), "no position") || strings.Contains(err.Error(), "204") {
			return nil, nil
		}
		return nil, err
	}

	var positions []broker.Position
	for _, ap := range resp.PortfolioResponse.AccountPortfolio {
		for _, p := range ap.Position {
			positions = append(positions, p.toBrokerPosition())
		}
	}
	return positions, nil
}

func (c *Client) ProbeConstraints(_ context.Context) (*broker.AccountConstraints, error) {
	return &broker.AccountConstraints{
		PDTRestricted:   false,
		DayTradeLimit:   3,
		ShortingEnabled: false, // conservative default for sandbox
		CryptoEnabled:   false,
		RateLimitRPM:    240, // 4 req/sec
	}, nil
}

func (c *Client) Close() error {
	return nil
}

// --- internal helpers ---

func (c *Client) listAccounts(ctx context.Context) ([]etradeAccount, error) {
	var resp etradeAccountListResponse
	if err := c.doJSON(ctx, "GET", "/v1/accounts/list", nil, &resp); err != nil {
		return nil, err
	}
	return resp.AccountListResponse.Accounts.Account, nil
}

func (c *Client) getBalance(ctx context.Context) (*etradeBalanceResponse, error) {
	var resp etradeBalanceResponse
	path := fmt.Sprintf("/v1/accounts/%s/balance?instType=BROKERAGE&realTimeNAV=true", c.accountIDKey)
	if err := c.doJSON(ctx, "GET", path, nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) shouldRenew(expiry string) bool {
	if expiry == "" {
		return false
	}
	t, err := time.Parse(time.RFC3339, expiry)
	if err != nil {
		return false
	}
	return time.Until(t) < 2*time.Hour
}

func (c *Client) persistTokens() {
	if c.profile == "" {
		return
	}
	bs, err := brokerstore.New(c.profile)
	if err != nil {
		return
	}
	creds, _ := bs.Load("etrade")
	if creds == nil {
		creds = &brokerstore.Credentials{
			APIKey:    c.consumerKey,
			APISecret: c.consumerSecret,
		}
	}
	creds.OAuthToken = c.accessToken
	creds.OAuthTokenSecret = c.accessSecret
	creds.OAuthExpiry = MidnightET().Format(time.RFC3339)
	creds.AccountID = c.accountIDKey
	_ = bs.Save("etrade", creds)
}

// doJSON executes an OAuth 1.0a signed request to the E-Trade API.
func (c *Client) doJSON(ctx context.Context, method, path string, body any, result any) error {
	fullURL := c.baseURL + path

	// Rate limiting.
	if err := c.limiter.Wait(ctx); err != nil {
		return fmt.Errorf("rate limit: %w", err)
	}

	var bodyReader io.Reader
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
		bodyReader = bytes.NewReader(bodyBytes)
	}

	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return err
	}

	// Build OAuth 1.0a signature and authorization header.
	oauthParams := oauthBaseParams(c.consumerKey, c.accessToken)
	signature := signRequest(method, c.baseURL+strings.SplitN(path, "?", 2)[0], oauthParams, c.consumerSecret, c.accessSecret)
	oauthParams["oauth_signature"] = signature
	req.Header.Set("Authorization", buildAuthHeader(oauthParams))

	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("etrade %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("etrade auth failed (%d): OAuth tokens may have expired; run `haiphen broker init`", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(respBody))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return fmt.Errorf("etrade %s %s (%d): %s", method, path, resp.StatusCode, msg)
	}

	if result != nil && len(respBody) > 0 {
		if err := json.Unmarshal(respBody, result); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}

	return nil
}
