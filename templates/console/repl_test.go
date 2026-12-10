package console

import (
	"bytes"
	"errors"
	"io"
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

// lines is a LineReader over a list; after the list it ends the input.
type lines struct {
	in   []string
	asks []string
}

func (l *lines) ReadLine(prompt string) (string, error) {
	l.asks = append(l.asks, prompt)
	if len(l.in) == 0 {
		return "", io.EOF
	}
	next := l.in[0]
	l.in = l.in[1:]
	if next == "^C" {
		return "", ErrInterrupt
	}
	return next, nil
}

func TestEditorSessionDrawsItsOwnPrompts(t *testing.T) {
	ev := &fake{values: map[string]any{"1 + 2": 3}}
	rd := &lines{in: []string{"func f() {", "}", "1 + 2"}}
	var out, errOut bytes.Buffer
	failed := Session{Out: &out, Err: &errOut, Lines: rd}.Run(ev)
	if failed != 0 || out.String() != "=> 3\n" || errOut.Len() != 0 {
		t.Fatalf("out=%q err=%q failed=%d", out.String(), errOut.String(), failed)
	}
	if want := []string{"> ", ". ", "> ", "> "}; strings.Join(rd.asks, "|") != strings.Join(want, "|") {
		t.Errorf("prompts = %q, want %q", rd.asks, want)
	}
}

func TestInterruptDropsTheStatementInProgress(t *testing.T) {
	ev := &fake{values: map[string]any{"1 + 2": 3}}
	rd := &lines{in: []string{"func f() {", "^C", "1 + 2"}}
	var out, errOut bytes.Buffer
	failed := Session{Out: &out, Err: &errOut, Lines: rd}.Run(ev)
	if failed != 0 || out.String() != "=> 3\n" {
		t.Fatalf("out=%q err=%q failed=%d", out.String(), errOut.String(), failed)
	}
	if got := ev.seen[len(ev.seen)-1]; got != "1 + 2\n" {
		t.Errorf("the line after Ctrl-C was evaluated as %q, joined to the abandoned one", got)
	}
}

func TestColorPaintsValuesOnlyWhenAsked(t *testing.T) {
	ev := &fake{values: map[string]any{"s": "hi"}}
	plain, _, _ := run(t, Session{}, "s\n", ev)
	colored, _, _ := run(t, Session{Color: true}, "s\n", ev)
	if plain != "=> \"hi\"\n" {
		t.Errorf("plain = %q", plain)
	}
	if want := "=> \x1b[32m\"hi\"\x1b[0m\n"; colored != want {
		t.Errorf("colored = %q, want %q", colored, want)
	}
}

func TestEnvShort(t *testing.T) {
	for env, want := range map[string]string{"development": "dev", "production": "prod", "test": "test", "staging": "staging", "": ""} {
		if got := EnvShort(env); got != want {
			t.Errorf("EnvShort(%q) = %q, want %q", env, got, want)
		}
	}
}

func TestPromptCountsLinesAndMarksContinuation(t *testing.T) {
	ev := &fake{values: map[string]any{"1 + 2": 3}}
	rd := &lines{in: []string{"1 + 2", "func f() {", "return", "}", "// skipped, not counted", "1 + 2"}}
	var out, errOut bytes.Buffer
	Session{Out: &out, Err: &errOut, Lines: rd, Label: "blog(dev)"}.Run(ev)
	want := []string{"blog(dev):001> ", "blog(dev):002> ", "blog(dev):003* ", "blog(dev):004* ", "blog(dev):005> ", "blog(dev):005> ", "blog(dev):006> "}
	if strings.Join(rd.asks, "|") != strings.Join(want, "|") {
		t.Errorf("prompts = %q\nwant      %q", rd.asks, want)
	}
}

func TestPlainPromptsWithoutALabel(t *testing.T) {
	rd := &lines{in: []string{"func f() {", "}"}}
	Session{Out: &bytes.Buffer{}, Err: &bytes.Buffer{}, Lines: rd}.Run(&fake{})
	if got := strings.Join(rd.asks, "|"); got != "> |. |> " {
		t.Errorf("prompts = %q", got)
	}
}

func TestHelpIsAnsweredByTheLoopNotTheInterpreter(t *testing.T) {
	ev := &fake{}
	out, _, failed := run(t, Session{Help: "HELP TEXT\n"}, "help\n  help()  \n", ev)
	if out != "HELP TEXT\nHELP TEXT\n" || failed != 0 || len(ev.seen) != 0 {
		t.Errorf("out=%q failed=%d seen=%q", out, failed, ev.seen)
	}
	// Inside an unfinished statement, help is just a line of it.
	ev = &fake{}
	out, _, _ = run(t, Session{Help: "HELP TEXT\n"}, "func f() {\nhelp\n}\n", ev)
	if strings.Contains(out, "HELP TEXT") {
		t.Errorf("help answered inside a statement: %q", out)
	}
}

func TestExitAndQuitEndTheSessionWithoutFailing(t *testing.T) {
	for _, word := range []string{"exit", "quit", " exit ", "quit()"} {
		ev := &fake{values: map[string]any{"1 + 2": 3}}
		out, errOut, failed := run(t, Session{}, "1 + 2\n"+word+"\n1 + 2\n", ev)
		if out != "=> 3\n" || errOut != "" || failed != 0 {
			t.Errorf("%q: out=%q err=%q failed=%d (lines after it must not run)", word, out, errOut, failed)
		}
	}
	// Through the editor too.
	rd := &lines{in: []string{"exit", "1 + 2"}}
	if failed := (Session{Out: &bytes.Buffer{}, Err: &bytes.Buffer{}, Lines: rd}).Run(&fake{}); failed != 0 || len(rd.in) != 1 {
		t.Errorf("failed=%d left=%v", failed, rd.in)
	}
}

func TestPipedSessionStaysPlain(t *testing.T) {
	ev := &fake{values: map[string]any{"1 + 2": 3}}
	out, _, _ := run(t, Session{Label: "blog(dev)"}, "1 + 2\n", ev)
	if out != "=> 3\n" {
		t.Errorf("a piped session printed %q, want only the result: no prompt, no colors", out)
	}
	out, _, _ = run(t, Session{Label: "blog(dev)", Echo: true}, "1 + 2\n", ev)
	if out != "> 1 + 2\n=> 3\n" {
		t.Errorf("--echo printed %q", out)
	}
}

func TestEchoPrintsTheHelpText(t *testing.T) {
	ev := &fake{}
	out, _, failed := run(t, Session{Echo: true, Help: "HELP\nTEXT\n"}, "help\n", ev)
	if out != "> help\nHELP\nTEXT\n" || failed != 0 {
		t.Errorf("out=%q failed=%d", out, failed)
	}
}
