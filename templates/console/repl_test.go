package console

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// fake answers from a table and calls a line incomplete while braces are open.
type fake struct {
	seen   []string
	values map[string]any
	fail   map[string]string
}

var errMore = errors.New("found 'EOF'")

func (f *fake) Eval(src string) (any, bool, error) {
	f.seen = append(f.seen, src)
	if strings.Count(src, "{") > strings.Count(src, "}") {
		return nil, false, errMore
	}
	key := strings.TrimSpace(src)
	if msg, bad := f.fail[key]; bad {
		return nil, false, errors.New(msg)
	}
	v, ok := f.values[key]
	return v, ok, nil
}

func (f *fake) Incomplete(err error) bool { return errors.Is(err, errMore) }

func run(t *testing.T, s Session, in string, ev Evaluator) (out, errOut string, failed int) {
	t.Helper()
	var o, e bytes.Buffer
	s.In, s.Out, s.Err = strings.NewReader(in), &o, &e
	failed = s.Run(ev)
	return o.String(), e.String(), failed
}

func TestPipedPrintsOnlyResults(t *testing.T) {
	ev := &fake{values: map[string]any{"1 + 2": 3, "x := 1": 1, `fmt.Println("hi")`: 3}}
	out, errOut, failed := run(t, Session{}, "x := 1\n1 + 2\nfmt.Println(\"hi\")\n", ev)
	if out != "=> 3\n" || errOut != "" || failed != 0 {
		t.Fatalf("out=%q err=%q failed=%d", out, errOut, failed)
	}
}

func TestMultiLineInputIsEvaluatedWhole(t *testing.T) {
	ev := &fake{}
	_, _, failed := run(t, Session{}, "func f() {\n\treturn\n}\n", ev)
	if failed != 0 {
		t.Fatalf("failed=%d", failed)
	}
	if got := ev.seen[len(ev.seen)-1]; got != "func f() {\n\treturn\n}\n" {
		t.Fatalf("last chunk = %q", got)
	}
}

func TestErrorsGoToErrAndCountAndTheRunContinues(t *testing.T) {
	ev := &fake{fail: map[string]string{"boom": "undefined: boom"}, values: map[string]any{"2": 2}}
	out, errOut, failed := run(t, Session{}, "boom\n2\n", ev)
	if failed != 1 || !strings.Contains(errOut, "undefined: boom") || out != "=> 2\n" {
		t.Fatalf("out=%q err=%q failed=%d", out, errOut, failed)
	}
}

func TestUnfinishedInputAtTheEndFails(t *testing.T) {
	_, errOut, failed := run(t, Session{}, "func f() {\n", &fake{})
	if failed != 1 || !strings.Contains(errOut, "unfinished") {
		t.Fatalf("err=%q failed=%d", errOut, failed)
	}
}

func TestEchoAndPromptMakeATranscript(t *testing.T) {
	ev := &fake{values: map[string]any{"1 + 2": 3}}
	out, _, _ := run(t, Session{Echo: true}, "# a note\n1 + 2\n", ev)
	if out != "# a note\n> 1 + 2\n=> 3\n" {
		t.Fatalf("out=%q", out)
	}
	out, _, _ = run(t, Session{Prompt: true}, "1 + 2\n", ev)
	if out != "> => 3\n> " {
		t.Fatalf("out=%q", out)
	}
}

func TestEchoes(t *testing.T) {
	for src, want := range map[string]bool{
		"1 + 2":                true,
		`s.ListPosts(ctx, 20)`: true,
		"post":                 true,
		"x := 1":               false,
		"x = 1":                false,
		"var x int":            false,
		"func f() {}":          false,
		`fmt.Println("a")`:     false,
		`fmt.Sprint(1)`:        true,
		"for {}":               false,
	} {
		if got := echoes(src); got != want {
			t.Errorf("echoes(%q) = %v, want %v", src, got, want)
		}
	}
}
