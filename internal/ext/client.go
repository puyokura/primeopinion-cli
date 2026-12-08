package ext

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"
)

const (
	APIRoot     = "https://api.primesurveys.com"
	RouterRoot  = "https://router.primesurveys.com"
	SupplierRef = "https://www.ihdresearch.com"
	UserAgent   = "Mozilla/5.0 (Linux; Android 15; SM-A546E Build/V417IR; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/110.0.5481.154 Mobile Safari/537.36"
)

type Option struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type Question struct {
	ID      string   `json:"id"`
	Type    string   `json:"type"`
	Text    string   `json:"question"`
	Answers []Option `json:"answers"`
}

type Client struct {
	HTTP *http.Client
}

func New() *Client { return &Client{HTTP: &http.Client{Timeout: 45 * time.Second}} }

func (c *Client) headers(req *http.Request, cid string) {
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Origin", SupplierRef)
	req.Header.Set("Referer", SupplierRef+"/?cid="+cid+"&language=ja&country=JP&ah=o28eK2mEfT")
	req.Header.Set("X-User-Locale", "ja")
	req.Header.Set("User-Agent", UserAgent)
}

// Questions fetches the supplier survey questions for a cid.
func (c *Client) Questions(cid string) ([]Question, error) {
	req, err := http.NewRequest(http.MethodGet, APIRoot+"/external-survey/questions?cid="+cid, nil)
	if err != nil {
		return nil, err
	}
	c.headers(req, cid)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, snippet(raw))
	}
	var payload struct {
		Popular []Question `json:"popular_questions"`
		System  *Question  `json:"system_question"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("decode questions: %w", err)
	}
	out := payload.Popular
	if payload.System != nil {
		out = append(out, *payload.System)
	}
	return out, nil
}

// Answer is one submitted question.
type Answer struct {
	ID        string   `json:"id"`
	DelayTime int      `json:"delay_time,omitempty"`
	Answers   []string `json:"answers"`
}

// Submit posts answers and then asks the router to finish the survey.
func (c *Client) Submit(cid string, answers []Answer) (string, error) {
	body := map[string]any{"cid": cid, "questions": answers}
	b, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequest(http.MethodPost, APIRoot+"/external-survey/answers", bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	c.headers(req, cid)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, snippet(raw))
	}
	// The supplier front-end calls this router after a successful submit.
	fin := RouterRoot + "/in/?ident=" + cid + "&sup=1&result=1"
	freq, err := http.NewRequest(http.MethodGet, fin, nil)
	if err != nil {
		return "", err
	}
	c.headers(freq, cid)
	fresp, err := c.HTTP.Do(freq)
	if err != nil {
		return fin, err
	}
	defer fresp.Body.Close()
	return fin, nil
}

func snippet(b []byte) string {
	if len(b) > 200 {
		b = b[:200]
	}
	return string(b)
}

var cidPattern = regexp.MustCompile(`https://www\.ihdresearch\.com/\?cid=([0-9a-fA-F-]{36})`)

// FindCID returns the most recent supplier survey cid in Chrome history bytes.
func FindCID(raw []byte) (string, bool) {
	m := cidPattern.FindAllSubmatch(raw, -1)
	if len(m) == 0 {
		return "", false
	}
	return string(m[len(m)-1][1]), true
}
