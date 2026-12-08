package ps

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const DefaultBase = "https://api.primeearn.com"

// Client calls the survey platform API. The survey platform authenticates with
// the user hash as a bearer token and also expects it as a `hash` query value.
type Client struct {
	Base  string
	UHash string
	HTTP  *http.Client
}

func New(uhash string) *Client {
	return &Client{Base: DefaultBase, UHash: uhash, HTTP: &http.Client{Timeout: 30 * time.Second}}
}

func (c *Client) do(method, path string, body any, out any) (int, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.Base+path, rd)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.UHash)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Origin", "https://app.primeopinion.com")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 15) Chrome/120 Mobile")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return resp.StatusCode, fmt.Errorf("unauthorized: survey user hash is missing or expired")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("HTTP %d: %s", resp.StatusCode, snippet(raw))
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, fmt.Errorf("decode response: %w", err)
		}
	}
	return resp.StatusCode, nil
}

// Surveys returns the available survey list and its feature flags.
func (c *Client) Surveys(limit int) (map[string]any, error) {
	if limit <= 0 {
		limit = 20
	}
	q := url.Values{}
	q.Set("hash", c.UHash)
	q.Set("limit", strconv.Itoa(limit))
	var out map[string]any
	_, err := c.do(http.MethodGet, "/surveys?"+q.Encode(), nil, &out)
	return out, err
}

// Qualification asks to start a survey. The response either carries a
// pre-qualification question or a qualified status with a survey URL.
func (c *Client) Qualification(survey string, policyOptIn bool) (map[string]any, error) {
	body := map[string]any{"survey": survey, "policy_optin": 0}
	if policyOptIn {
		body["policy_optin"] = 1
	}
	var out map[string]any
	_, err := c.do(http.MethodPost, "/qualification", body, &out)
	return out, err
}

// Answer submits one pre-qualification answer. The platform requires an array
// even for single-choice questions.
func (c *Client) Answer(survey, question string, answers []string, skip bool) (map[string]any, error) {
	body := map[string]any{
		"survey":        survey,
		"question":      question,
		"answer":        answers,
		"uhash":         c.UHash,
		"skip_question": skip,
	}
	var out map[string]any
	_, err := c.do(http.MethodPost, "/answers", body, &out)
	return out, err
}

// App returns the survey platform app metadata for the current user.
func (c *Client) App() (map[string]any, error) {
	q := url.Values{}
	q.Set("hash", c.UHash)
	var out map[string]any
	_, err := c.do(http.MethodGet, "/v1/app?"+q.Encode(), nil, &out)
	return out, err
}

func snippet(b []byte) string {
	if len(b) > 200 {
		b = b[:200]
	}
	return string(b)
}
