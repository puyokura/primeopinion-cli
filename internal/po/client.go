package po

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const DefaultBase = "https://api.primeopinion.com"

// Client calls the PrimeOpinion account API with a bearer session token.
type Client struct {
	Base  string
	Token string
	HTTP  *http.Client
}

func New(token string) *Client {
	return &Client{Base: DefaultBase, Token: token, HTTP: &http.Client{Timeout: 25 * time.Second}}
}

func (c *Client) get(path string, out any) error {
	req, err := http.NewRequest(http.MethodGet, c.Base+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Origin", "https://app.primeopinion.com")
	req.Header.Set("Referer", "https://app.primeopinion.com/")
	req.Header.Set("X-User-Platform", "android")
	req.Header.Set("X-User-Locale", "ja")
	req.Header.Set("X-User-Locale-V2", "ja-JP")
	req.Header.Set("X-Ws-Connection", "soketi")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return fmt.Errorf("unauthorized: session token is stale; re-import from the device")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, snippet(body))
	}
	return json.Unmarshal(body, out)
}

// User returns the account profile payload.
func (c *Client) User() (map[string]any, error) {
	var out map[string]any
	err := c.get("/api/user", &out)
	return out, err
}

// Profile returns the profile statistics payload.
func (c *Client) Profile() (map[string]any, error) {
	var out map[string]any
	err := c.get("/api/profile", &out)
	return out, err
}

func snippet(b []byte) string {
	if len(b) > 200 {
		b = b[:200]
	}
	return string(b)
}
