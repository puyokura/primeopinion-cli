package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/puyokura/primeopinion-cli/internal/device"
	"github.com/puyokura/primeopinion-cli/internal/ext"
)

func surveysExt(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: primeopinion surveys ext questions|answer|cid")
		return 2
	}
	switch args[0] {
	case "questions":
		return extQuestions(args[1:], stdout, stderr)
	case "answer":
		return extAnswer(args[1:], stdout, stderr)
	case "cid":
		return extCID(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown surveys ext command %q\n", args[0])
		return 2
	}
}

func extQuestions(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("surveys ext questions", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "JSON output")
	flags, pos := splitArgs(args, map[string]bool{})
	if err := fs.Parse(flags); err != nil {
		return 2
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "usage: primeopinion surveys ext questions CID")
		return 2
	}
	qs, err := ext.New().Questions(pos[0])
	if err != nil {
		return fail(stderr, 1, err)
	}
	if *asJSON {
		printJSON(stdout, qs)
		return 0
	}
	for i, q := range qs {
		fmt.Fprintf(stdout, "[%d] %s (%s)\n%s\n", i, q.Type, q.ID, q.Text)
		for _, a := range q.Answers {
			fmt.Fprintf(stdout, "  %s  %s\n", a.ID, a.Text)
		}
	}
	return 0
}

func extAnswer(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("surveys ext answer", flag.ContinueOnError)
	fs.SetOutput(stderr)
	file := fs.String("file", "", "answers JSON file")
	flags, pos := splitArgs(args, map[string]bool{"--file": true, "-file": true})
	if err := fs.Parse(flags); err != nil {
		return 2
	}
	if len(pos) != 1 || *file == "" {
		fmt.Fprintln(stderr, "usage: primeopinion surveys ext answer CID --file answers.json")
		return 2
	}
	raw, err := os.ReadFile(*file)
	if err != nil {
		return fail(stderr, 1, err)
	}
	answers, err := parseAnswers(raw)
	if err != nil {
		return fail(stderr, 1, err)
	}
	final, err := ext.New().Submit(pos[0], answers)
	if err != nil {
		return fail(stderr, 1, err)
	}
	fmt.Fprintf(stdout, "submitted %d answers\n", len(answers))
	if final != "" {
		fmt.Fprintf(stdout, "completion redirect: %s\n", final)
	}
	return 0
}

// parseAnswers accepts a full {"questions":[...]} payload, an array of answer
// objects, or a map of question id to answer ids.
func parseAnswers(raw []byte) ([]ext.Answer, error) {
	var full struct {
		Questions []ext.Answer `json:"questions"`
	}
	if err := json.Unmarshal(raw, &full); err == nil && len(full.Questions) > 0 {
		normalizeDelays(full.Questions)
		return full.Questions, nil
	}
	var list []ext.Answer
	if err := json.Unmarshal(raw, &list); err == nil && len(list) > 0 {
		normalizeDelays(list)
		return list, nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err == nil {
		out := make([]ext.Answer, 0, len(m))
		for id, v := range m {
			a := ext.Answer{ID: id}
			switch val := v.(type) {
			case string:
				a.Answers = []string{val}
			case []any:
				for _, x := range val {
					if s, ok := x.(string); ok {
						a.Answers = append(a.Answers, s)
					}
				}
			default:
				return nil, fmt.Errorf("unsupported answer value for %s", id)
			}
			out = append(out, a)
		}
		normalizeDelays(out)
		return out, nil
	}
	return nil, fmt.Errorf("answers file must be a questions array or a question-id map")
}

func normalizeDelays(in []ext.Answer) {
	for i := range in {
		if in[i].DelayTime <= 0 {
			in[i].DelayTime = 15000 + i*3000
		}
	}
}

func extCID(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("surveys ext cid", flag.ContinueOnError)
	fs.SetOutput(stderr)
	history := fs.String("history", "", "local Chrome History file")
	flags, _ := splitArgs(args, map[string]bool{"--history": true, "-history": true})
	if err := fs.Parse(flags); err != nil {
		return 2
	}
	var raw []byte
	var err error
	if *history != "" {
		raw, err = os.ReadFile(*history)
	} else {
		adb, aerr := device.ADBCommand()
		if aerr != nil {
			return fail(stderr, 1, aerr)
		}
		raw, err = device.ChromeHistory(adb)
	}
	if err != nil {
		return fail(stderr, 1, err)
	}
	cid, ok := ext.FindCID(raw)
	if !ok {
		return fail(stderr, 1, fmt.Errorf("no supplier survey URL found in Chrome history; open the survey first"))
	}
	fmt.Fprintln(stdout, cid)
	return 0
}
