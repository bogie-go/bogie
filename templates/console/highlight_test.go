package console

import (
	"regexp"
	"strings"
	"testing"
)

var escapes = regexp.MustCompile("\x1b\\[[0-9;]*m")

func TestPlan(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	for _, c := range []struct {
		name            string
		in, out         bool
		env             func(string) string
		wantEdit, color bool
	}{
		{"a terminal", true, true, env("TERM", "xterm-256color"), true, true},
		{"stdin piped", false, true, env("TERM", "xterm"), false, false},
		{"stdout piped", true, false, env("TERM", "xterm"), false, false},
		{"both piped", false, false, env(), false, false},
		{"NO_COLOR set keeps the editor", true, true, env("TERM", "xterm", "NO_COLOR", "1"), true, false},
		{"NO_COLOR with any non-empty value", true, true, env("TERM", "xterm", "NO_COLOR", "false"), true, false},
		{"NO_COLOR empty does not count", true, true, env("TERM", "xterm", "NO_COLOR", ""), true, true},
		{"TERM=dumb has neither", true, true, env("TERM", "dumb"), false, false},
		{"TERM unset is still a terminal", true, true, env(), true, true},
	} {
		edit, color := Plan(c.in, c.out, c.env)
		if edit != c.wantEdit || color != c.color {
			t.Errorf("%s: edit=%v color=%v, want %v %v", c.name, edit, color, c.wantEdit, c.color)
		}
	}
}

func TestHighlightColorsTokensAndNothingElse(t *testing.T) {
	got := Highlight(`for i := 0; i < 3; i++ { s.Name("x", 'y', nil) } // done`)
	for _, want := range []string{
		keyword + "for" + reset,
		number + "0" + reset,
		str + `"x"` + reset,
		str + `'y'` + reset,
		builtin + "nil" + reset,
		comment + "// done" + reset,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	// A name the program chose is not painted.
	if strings.Contains(got, "\x1b[3"+"1m") || strings.Contains(got, "s"+reset) {
		t.Errorf("an identifier was painted: %q", got)
	}
}

// What is typed at a prompt is rarely valid Go yet; the text must survive.
func TestHighlightKeepsTheTextWhatEverIsTyped(t *testing.T) {
	for _, src := range []string{
		"",
		"   ",
		`s.CreatePost(ctx, models.Post{Title: "half`,
		"x := `raw\nstring",
		"func (",
		"a\tb  c",
		"héllo := \"wörld\"",
		"&models.Post{ID:1, Title:\"x\"}",
		"<nil>",
		"\x00\xff",
		"x\r\n",
		"0x1F + 1e3 + 2i",
		"/* open",
	} {
		if got := escapes.ReplaceAllString(Highlight(src), ""); got != src {
			t.Errorf("Highlight(%q) minus its colors = %q", src, got)
		}
	}
}

func TestHighlightLeavesPlainTextPlain(t *testing.T) {
	for _, src := range []string{"", "   ", "foo.Bar(baz)", "x + y"} {
		if got := Highlight(src); got != src {
			t.Errorf("Highlight(%q) = %q, want it unchanged", src, got)
		}
	}
}
