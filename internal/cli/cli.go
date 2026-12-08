package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/puyokura/primeopinion-cli/internal/device"
	"github.com/puyokura/primeopinion-cli/internal/po"
	"github.com/puyokura/primeopinion-cli/internal/ps"
	"github.com/puyokura/primeopinion-cli/internal/state"
)

const Version = "0.1.0"

// Run dispatches one CLI invocation and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stdout)
		return 0
	}
	switch args[0] {
	case "help", "-h", "--help":
		usage(stdout)
		return 0
	case "version", "-V", "--version":
		fmt.Fprintf(stdout, "primeopinion %s\n", Version)
		return 0
	case "doctor":
		return cmdDoctor(args[1:], stdout, stderr)
	case "auth":
		return cmdAuth(args[1:], stdout, stderr)
	case "profile":
		return cmdProfile(args[1:], stdout, stderr)
	case "surveys":
		return cmdSurveys(args[1:], stdout, stderr)
	case "device":
		return cmdDevice(args[1:], stdout, stderr)
	case "mcp":
		return cmdMCP(stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `primeopinion - Prime Opinion CLI/MCP client

Usage:
  primeopinion auth device [--state FILE] [--adb PATH]
  primeopinion auth import [--token VALUE] [--ps-uhash VALUE] [--state FILE]
  primeopinion auth show [--state FILE]
  primeopinion doctor [--json] [--state FILE]
  primeopinion profile [--json] [--state FILE]
  primeopinion surveys list [--limit N] [--json] [--state FILE]
  primeopinion surveys start HASH [--policy=false] [--open] [--json] [--state FILE]
  primeopinion surveys answer HASH --question ID [--answer ID,ID] [--skip] [--open] [--json] [--state FILE]
  primeopinion surveys open URL
  primeopinion surveys ext questions CID [--json]
  primeopinion surveys ext answer CID --file FILE
  primeopinion surveys ext cid [--history FILE]
  primeopinion device shot [--out FILE]
  primeopinion device tap X Y
  primeopinion device swipe X1 Y1 X2 Y2 [--duration ms]
  primeopinion mcp
  primeopinion version

Environment:
  PRIMEOPINION_STATE   state file path
  PRIMEOPINION_ADB     adb executable for the emulator
  PRIMEOPINION_CDP_PORT local port used for WebView debugging
`)
}

func fail(stderr io.Writer, code int, err error) int {
	fmt.Fprintf(stderr, "error: %v\n", err)
	return code
}

func loadState(path string) (*state.State, int, error) {
	s, err := state.Load(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 3, fmt.Errorf("not authenticated: state file not found at %s", path)
		}
		return nil, 3, err
	}
	if err := s.Validate(); err != nil {
		return nil, 3, err
	}
	return s, 0, nil
}

func printJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// ---- auth ----

func cmdAuth(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: primeopinion auth device|import|show")
		return 2
	}
	switch args[0] {
	case "device":
		return authDevice(args[1:], stdout, stderr)
	case "import":
		return authImport(args[1:], stdout, stderr)
	case "show":
		return authShow(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown auth command %q\n", args[0])
		return 2
	}
}

func authDevice(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("auth device", flag.ContinueOnError)
	fs.SetOutput(stderr)
	statePath := fs.String("state", "", "state file path")
	adbPath := fs.String("adb", "", "adb executable")
	appToken := fs.String("app-token", "primeopinion", "substring identifying the app process")
	port := fs.Int("port", 0, "local CDP port (0 picks a free port)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *adbPath != "" {
		os.Setenv("PRIMEOPINION_ADB", *adbPath)
	}
	adb, err := device.ADBCommand()
	if err != nil {
		return fail(stderr, 1, err)
	}
	pid, err := device.FindAppPID(adb, *appToken)
	if err != nil {
		return fail(stderr, 1, err)
	}
	cdpPort := *port
	if cdpPort == 0 {
		cdpPort, err = device.FreePort()
		if err != nil {
			return fail(stderr, 1, err)
		}
	}
	cookies, err := device.CookieJar(adb, pid, cdpPort)
	if err != nil {
		return fail(stderr, 1, err)
	}
	s := &state.State{
		AuthToken:    cookies["auth-token"],
		PSUHash:      cookies["ps-uhash"],
		PSUUID:       cookies["ps-uuid"],
		PSAppID:      cookies["ps-app"],
		PSShash:      cookies["ps-shash"],
		Localization: cookies["localization"],
		Source:       "device",
	}
	if s.AuthToken == "" {
		return fail(stderr, 3, errors.New("auth-token cookie not found; open the app and sign in"))
	}
	path := state.Path(*statePath)
	if err := state.Save(path, s); err != nil {
		return fail(stderr, 1, err)
	}
	fmt.Fprintf(stdout, "imported session from %s (auth token length %d, survey hash length %d)\n", adb, len(s.AuthToken), len(s.PSUHash))
	fmt.Fprintf(stdout, "state: %s\n", path)
	return 0
}

func authImport(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("auth import", flag.ContinueOnError)
	fs.SetOutput(stderr)
	statePath := fs.String("state", "", "state file path")
	token := fs.String("token", "", "PrimeOpinion bearer token")
	uhash := fs.String("ps-uhash", "", "survey platform user hash")
	uuid := fs.String("ps-uuid", "", "survey platform user id")
	app := fs.String("ps-app", "", "survey platform publisher id")
	shash := fs.String("ps-shash", "", "survey platform signature hash")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	existing, _ := state.Load(state.Path(*statePath))
	if existing == nil {
		existing = &state.State{}
	}
	if *token != "" {
		existing.AuthToken = *token
	}
	if *uhash != "" {
		existing.PSUHash = *uhash
	}
	if *uuid != "" {
		existing.PSUUID = *uuid
	}
	if *app != "" {
		existing.PSAppID = *app
	}
	if *shash != "" {
		existing.PSShash = *shash
	}
	existing.Source = "manual"
	if existing.AuthToken == "" {
		return fail(stderr, 3, errors.New("--token is required when no existing state has one"))
	}
	path := state.Path(*statePath)
	if err := state.Save(path, existing); err != nil {
		return fail(stderr, 1, err)
	}
	fmt.Fprintf(stdout, "saved state to %s\n", path)
	return 0
}

func authShow(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("auth show", flag.ContinueOnError)
	fs.SetOutput(stderr)
	statePath := fs.String("state", "", "state file path")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	s, code, err := loadState(state.Path(*statePath))
	if err != nil {
		return fail(stderr, code, err)
	}
	// Only presence and lengths are reported; values stay secret.
	fmt.Fprintf(stdout, "state: %s\n", state.Path(*statePath))
	fmt.Fprintf(stdout, "account token: present (%d chars)\n", len(s.AuthToken))
	fmt.Fprintf(stdout, "survey user hash: %s\n", presence(s.PSUHash))
	fmt.Fprintf(stdout, "survey publisher id: %s\n", presence(s.PSAppID))
	fmt.Fprintf(stdout, "source: %s saved_at: %s\n", s.Source, s.SavedAt)
	return 0
}

func presence(v string) string {
	if v == "" {
		return "missing"
	}
	return fmt.Sprintf("present (%d chars)", len(v))
}

// ---- doctor ----

func cmdDoctor(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	statePath := fs.String("state", "", "state file path")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	result := map[string]any{}
	ok := true
	s, code, err := loadState(state.Path(*statePath))
	if err != nil {
		result["state"] = err.Error()
		ok = false
		code = 3
	} else {
		result["state"] = "ok"
		poClient := po.New(s.AuthToken)
		if _, err := poClient.User(); err != nil {
			result["account_api"] = err.Error()
			ok = false
		} else {
			result["account_api"] = "ok"
		}
		if s.PSUHash != "" {
			if _, err := ps.New(s.PSUHash).App(); err != nil {
				result["surveys_api"] = err.Error()
				ok = false
			} else {
				result["surveys_api"] = "ok"
			}
		} else {
			result["surveys_api"] = "missing user hash"
		}
	}
	if *asJSON {
		printJSON(stdout, result)
	} else {
		keys := make([]string, 0, len(result))
		for k := range result {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(stdout, "%-12s %v\n", k, result[k])
		}
	}
	if !ok {
		return code
	}
	return 0
}

// ---- profile ----

func cmdProfile(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("profile", flag.ContinueOnError)
	fs.SetOutput(stderr)
	statePath := fs.String("state", "", "state file path")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	s, code, err := loadState(state.Path(*statePath))
	if err != nil {
		return fail(stderr, code, err)
	}
	user, err := po.New(s.AuthToken).User()
	if err != nil {
		return fail(stderr, 1, err)
	}
	if *asJSON {
		printJSON(stdout, user)
		return 0
	}
	for _, k := range []string{"id", "country", "level", "coins_balance", "currency_balance", "minimum_payout_usd", "created_at", "locale_v2"} {
		if v, found := user[k]; found {
			fmt.Fprintf(stdout, "%-18s %v\n", k, v)
		}
	}
	return 0
}

// ---- surveys ----

func cmdSurveys(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: primeopinion surveys list|start|answer")
		return 2
	}
	switch args[0] {
	case "list":
		return surveysList(args[1:], stdout, stderr)
	case "start":
		return surveysStart(args[1:], stdout, stderr)
	case "answer":
		return surveysAnswer(args[1:], stdout, stderr)
	case "open":
		return surveysOpen(args[1:], stdout, stderr)
	case "ext":
		return surveysExt(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown surveys command %q\n", args[0])
		return 2
	}
}

func surveysClient(stderr io.Writer, statePath string) (*ps.Client, int) {
	s, code, err := loadState(statePath)
	if err != nil {
		return nil, fail(stderr, code, err)
	}
	if s.PSUHash == "" {
		return nil, fail(stderr, 3, errors.New("survey user hash is missing; re-import the device session"))
	}
	return ps.New(s.PSUHash), 0
}

func surveysList(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("surveys list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	statePath := fs.String("state", "", "state file path")
	limit := fs.Int("limit", 20, "maximum surveys")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	c, code := surveysClient(stderr, state.Path(*statePath))
	if c == nil {
		return code
	}
	resp, err := c.Surveys(*limit)
	if err != nil {
		return fail(stderr, 1, err)
	}
	if *asJSON {
		printJSON(stdout, resp)
		return 0
	}
	items, _ := resp["surveys"].([]any)
	fmt.Fprintf(stdout, "%-38s %7s %6s %5s %s\n", "hash", "reward", "loi", "bonus", "flags")
	for _, it := range items {
		m, _ := it.(map[string]any)
		flags := []string{}
		if b, _ := m["feature"].(bool); b {
			flags = append(flags, "feature")
		}
		if b, _ := m["hot"].(bool); b {
			flags = append(flags, "hot")
		}
		if b, _ := m["vip"].(bool); b {
			flags = append(flags, "vip")
		}
		fmt.Fprintf(stdout, "%-38v %7v %6v %5v %s\n", m["hash"], m["user_reward"], m["loi"], m["bonus"], strings.Join(flags, ","))
	}
	return 0
}

// splitArgs separates flags from positional arguments so that users may place
// the survey hash before the options. valueFlags lists flags that consume the
// following token.
func splitArgs(args []string, valueFlags map[string]bool) (flags []string, positional []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			name := a
			if eq := strings.IndexByte(a, '='); eq >= 0 {
				name = a[:eq]
			}
			if valueFlags[name] && !strings.Contains(a, "=") && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		positional = append(positional, a)
	}
	return flags, positional
}

func surveysStart(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("surveys start", flag.ContinueOnError)
	fs.SetOutput(stderr)
	statePath := fs.String("state", "", "state file path")
	policy := fs.Bool("policy", true, "accept the survey privacy policy")
	open := fs.Bool("open", false, "open the survey URL on the device")
	asJSON := fs.Bool("json", false, "JSON output")
	flags, pos := splitArgs(args, map[string]bool{"--state": true, "-state": true})
	if err := fs.Parse(flags); err != nil {
		return 2
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: primeopinion surveys start HASH")
		return 2
	}
	sp := state.Path(*statePath)
	s, code, err := loadState(sp)
	if err != nil {
		return fail(stderr, code, err)
	}
	if s.PSUHash == "" {
		return fail(stderr, 3, errors.New("survey user hash is missing; re-import the device session"))
	}
	if err := qualifyGate(sp, s); err != nil {
		return fail(stderr, 1, err)
	}
	resp, err := ps.New(s.PSUHash).Qualification(pos[0], *policy)
	if err != nil {
		return fail(stderr, 1, err)
	}
	if *asJSON {
		printJSON(stdout, resp)
		if *open {
			openFlowURL(stderr, resp)
		}
		return 0
	}
	printFlow(stdout, resp)
	if *open {
		openFlowURL(stderr, resp)
	}
	return 0
}

func surveysAnswer(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("surveys answer", flag.ContinueOnError)
	fs.SetOutput(stderr)
	statePath := fs.String("state", "", "state file path")
	question := fs.String("question", "", "question id")
	answer := fs.String("answer", "", "comma separated answer ids")
	skip := fs.Bool("skip", false, "skip the question when allowed")
	open := fs.Bool("open", false, "open the survey URL on the device")
	asJSON := fs.Bool("json", false, "JSON output")
	flags, pos := splitArgs(args, map[string]bool{"--state": true, "-state": true, "--question": true, "-question": true, "--answer": true, "-answer": true})
	if err := fs.Parse(flags); err != nil {
		return 2
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: primeopinion surveys answer HASH --question ID --answer ID")
		return 2
	}
	if *question == "" {
		fmt.Fprintln(stderr, "--question is required")
		return 2
	}
	var ids []string
	if *answer != "" {
		for _, p := range strings.Split(*answer, ",") {
			if p = strings.TrimSpace(p); p != "" {
				ids = append(ids, p)
			}
		}
	}
	if !*skip && len(ids) == 0 {
		fmt.Fprintln(stderr, "provide --answer or --skip")
		return 2
	}
	c, code := surveysClient(stderr, state.Path(*statePath))
	if c == nil {
		return code
	}
	resp, err := c.Answer(pos[0], *question, ids, *skip)
	if err != nil {
		return fail(stderr, 1, err)
	}
	if *asJSON {
		printJSON(stdout, resp)
		if *open {
			openFlowURL(stderr, resp)
		}
		return 0
	}
	printFlow(stdout, resp)
	if *open {
		openFlowURL(stderr, resp)
	}
	return 0
}

func openFlowURL(w io.Writer, resp map[string]any) {
	u, _ := resp["url"].(string)
	if u == "" {
		return
	}
	adb, err := device.ADBCommand()
	if err != nil {
		fmt.Fprintf(w, "open: %v\n", err)
		return
	}
	if err := device.OpenURL(adb, u); err != nil {
		fmt.Fprintf(w, "open: %v\n", err)
		return
	}
	fmt.Fprintln(w, "opened the survey on the device")
}

// printFlow renders the qualification/answer state machine response.
func printFlow(w io.Writer, resp map[string]any) {
	if status, _ := resp["status"].(string); status != "" {
		fmt.Fprintf(w, "status: %s\n", status)
	}
	if msg, _ := resp["message"].(string); msg != "" {
		fmt.Fprintf(w, "message: %s\n", msg)
	}
	if u, _ := resp["url"].(string); u != "" {
		fmt.Fprintf(w, "url: %s\n", u)
	}
	qs, _ := resp["questions"].(map[string]any)
	if len(qs) == 0 {
		return
	}
	if avail, ok := qs["available"]; ok {
		fmt.Fprintf(w, "remaining questions: %v\n", avail)
	}
	cur, _ := qs["current"].(map[string]any)
	if len(cur) == 0 {
		return
	}
	fmt.Fprintf(w, "question: %v\n", cur["question"])
	fmt.Fprintf(w, "question_id: %v\n", cur["id"])
	fmt.Fprintf(w, "type: %v skippable: %v\n", cur["type"], cur["is_skippable"])
	answers, _ := cur["answers"].([]any)
	for _, a := range answers {
		m, _ := a.(map[string]any)
		fmt.Fprintf(w, "  %v  %v\n", m["id"], m["text"])
	}
}

func surveysOpen(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("surveys open", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: primeopinion surveys open URL")
		return 2
	}
	adb, err := device.ADBCommand()
	if err != nil {
		return fail(stderr, 1, err)
	}
	if err := device.OpenURL(adb, fs.Arg(0)); err != nil {
		return fail(stderr, 1, err)
	}
	fmt.Fprintln(stdout, "opened the survey on the device")
	return 0
}
