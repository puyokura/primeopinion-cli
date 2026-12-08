package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/puyokura/primeopinion-cli/internal/po"
	"github.com/puyokura/primeopinion-cli/internal/ps"
	"github.com/puyokura/primeopinion-cli/internal/state"
)

const protocolVersion = "2024-11-05"

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type response struct {
	JSONRPC string `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any    `json:"result,omitempty"`
	Error   *rpcErr `json:"error,omitempty"`
}

type rpcErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Serve runs the stdio JSON-RPC server until stdin closes.
func Serve(in io.Reader, out io.Writer, statePath string) error {
	var mu sync.Mutex
	var wg sync.WaitGroup
	write := func(v any) {
		mu.Lock()
		defer mu.Unlock()
		b, err := json.Marshal(v)
		if err != nil {
			return
		}
		b = append(b, '\n')
		_, _ = out.Write(b)
	}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var req request
		if err := json.Unmarshal(line, &req); err != nil {
			write(response{JSONRPC: "2.0", Error: &rpcErr{Code: -32700, Message: "parse error"}})
			continue
		}
		wg.Add(1)
		go func(req request) {
			defer wg.Done()
			write(handle(req, statePath))
		}(req)
	}
	wg.Wait()
	return sc.Err()
}

func handle(req request, statePath string) response {
	resp := response{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		resp.Result = map[string]any{
			"protocolVersion": protocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "primeopinion", "version": "0.1.0"},
		}
	case "notifications/initialized", "notifications/cancelled":
		return response{JSONRPC: "2.0"}
	case "ping":
		resp.Result = map[string]any{}
	case "tools/list":
		resp.Result = map[string]any{"tools": tools()}
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			resp.Error = &rpcErr{Code: -32602, Message: "invalid params"}
			return resp
		}
		res, err := call(p.Name, p.Arguments, statePath)
		if err != nil {
			// Tool errors are results with isError so the agent can read them.
			resp.Result = map[string]any{
				"content": []any{map[string]any{"type": "text", "text": err.Error()}},
				"isError": true,
			}
			return resp
		}
		resp.Result = map[string]any{"content": []any{map[string]any{"type": "text", "text": res}}}
		return resp
	default:
		resp.Error = &rpcErr{Code: -32601, Message: "method not found"}
	}
	if resp.Result == nil && resp.Error == nil {
		resp.Result = map[string]any{}
	}
	return resp
}

func tools() []map[string]any {
	return []map[string]any{
		{
			"name":        "primeopinion_profile",
			"description": "Return the signed-in account profile summary.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"name":        "primeopinion_surveys",
			"description": "List available surveys with reward, length and flags.",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"limit": map[string]any{"type": "integer", "description": "maximum surveys"}},
			},
		},
		{
			"name":        "primeopinion_survey_start",
			"description": "Start a survey and return the next pre-qualification question or the survey URL.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"hash":   map[string]any{"type": "string", "description": "survey hash"},
					"policy": map[string]any{"type": "boolean", "description": "accept the survey privacy policy"},
				},
				"required": []string{"hash"},
			},
		},
		{
			"name":        "primeopinion_survey_answer",
			"description": "Submit pre-qualification answers and return the next question or the final status.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"hash":     map[string]any{"type": "string"},
					"question": map[string]any{"type": "string", "description": "question id"},
					"answers":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "answer ids"},
					"skip":     map[string]any{"type": "boolean"},
				},
				"required": []string{"hash", "question"},
			},
		},
		{
			"name":        "primeopinion_doctor",
			"description": "Check state and API reachability without changing anything.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
	}
}

func call(name string, args map[string]any, statePath string) (string, error) {
	s, err := state.Load(statePath)
	if err != nil {
		return "", fmt.Errorf("not authenticated: %w", err)
	}
	switch name {
	case "primeopinion_profile":
		user, err := po.New(s.AuthToken).User()
		if err != nil {
			return "", err
		}
		pick := map[string]any{}
		for _, k := range []string{"id", "country", "level", "coins_balance", "currency_balance", "minimum_payout_usd", "created_at", "locale_v2"} {
			if v, ok := user[k]; ok {
				pick[k] = v
			}
		}
		return jsonText(pick)
	case "primeopinion_surveys":
		c, err := psClient(s)
		if err != nil {
			return "", err
		}
		limit := 20
		if v, ok := args["limit"].(float64); ok && v > 0 {
			limit = int(v)
		}
		resp, err := c.Surveys(limit)
		if err != nil {
			return "", err
		}
		return jsonText(resp)
	case "primeopinion_survey_start":
		c, err := psClient(s)
		if err != nil {
			return "", err
		}
		h, _ := args["hash"].(string)
		if h == "" {
			return "", fmt.Errorf("hash is required")
		}
		policy := true
		if v, ok := args["policy"].(bool); ok {
			policy = v
		}
		resp, err := c.Qualification(h, policy)
		if err != nil {
			return "", err
		}
		return jsonText(resp)
	case "primeopinion_survey_answer":
		c, err := psClient(s)
		if err != nil {
			return "", err
		}
		h, _ := args["hash"].(string)
		q, _ := args["question"].(string)
		if h == "" || q == "" {
			return "", fmt.Errorf("hash and question are required")
		}
		var ids []string
		if raw, ok := args["answers"].([]any); ok {
			for _, v := range raw {
				if s, ok := v.(string); ok {
					ids = append(ids, s)
				}
			}
		}
		skip, _ := args["skip"].(bool)
		resp, err := c.Answer(h, q, ids, skip)
		if err != nil {
			return "", err
		}
		return jsonText(resp)
	case "primeopinion_doctor":
		out := map[string]any{}
		if _, err := po.New(s.AuthToken).User(); err != nil {
			out["account_api"] = err.Error()
		} else {
			out["account_api"] = "ok"
		}
		if c, err := psClient(s); err != nil {
			out["surveys_api"] = err.Error()
		} else if _, err := c.App(); err != nil {
			out["surveys_api"] = err.Error()
		} else {
			out["surveys_api"] = "ok"
		}
		return jsonText(out)
	default:
		return "", fmt.Errorf("unknown tool %q", name)
	}
}

func psClient(s *state.State) (*ps.Client, error) {
	if s.PSUHash == "" {
		return nil, fmt.Errorf("survey user hash is missing; run auth device again")
	}
	return ps.New(s.PSUHash), nil
}

func jsonText(v any) (string, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// StatePath is exposed for the CLI wrapper.
func StatePath() string { return state.Path("") }

var _ = os.Stdin
