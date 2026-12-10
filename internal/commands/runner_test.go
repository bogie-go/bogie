package commands

import (
	"bytes"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// lineOf is the 1-based line of the first line containing needle, in the part
// of out after its //line directive, as the user's file counts it.
func lineOf(t *testing.T, out, directive, needle string) int {
	t.Helper()
	lines := strings.Split(out, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "//line "+directive+":1") {
			for j := i + 1; j < len(lines); j++ {
				if strings.Contains(lines[j], needle) {
					return j - i
				}
			}
		}
	}
	t.Fatalf("no %q after //line %s:1 in:\n%s", needle, directive, out)
	return 0
}

func parses(t *testing.T, out string) {
	t.Helper()
	if _, err := parser.ParseFile(token.NewFileSet(), "script.go", out, 0); err != nil {
		t.Errorf("the wrapped script does not parse: %v\n%s", err, out)
	}
}

func TestWrapScriptStatementsBecomeTheBodyOfRun(t *testing.T) {
	out, err := wrapScript("post, err := s.GetPost(ctx, \"1\")\nif err != nil {\n\treturn err\n}\n", "x.go", "example.com/blog")
	if err != nil {
		t.Fatal(err)
	}
	parses(t, out)
	for _, want := range []string{"func run() error {\n//line x.go:1\npost, err", "\treturn nil\n}", `"example.com/blog/app/models"`, "var _ = fmt.Sprint"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if got := lineOf(t, out, "x.go", "if err != nil"); got != 2 {
		t.Errorf("`if err` is on line %d of the script, want 2", got)
	}
}

func TestWrapScriptDeclarationsKeepTheirLines(t *testing.T) {
	src := "func Map[T, U any](xs []T, f func(T) U) []U {\n\treturn nil\n}\n\nfunc run() error { return nil }\n"
	out, err := wrapScript(src, "x.go", "example.com/blog")
	if err != nil {
		t.Fatal(err)
	}
	parses(t, out)
	if strings.Contains(out, "return nil\n}\n\treturn nil\n}") {
		t.Error("declarations were wrapped as statements")
	}
	if got := lineOf(t, out, "x.go", "func run()"); got != 5 {
		t.Errorf("func run is on line %d, want 5", got)
	}
}

func TestWrapScriptMergesTheScriptsOwnImports(t *testing.T) {
	src := "package main\n\nimport (\n\t\"fmt\"\n\tsc \"strconv\"\n\t\"sort\"\n)\n\nfunc run() error {\n\tfmt.Println(sc.Itoa(1), sort.IsSorted(nil))\n\treturn nil\n}\n"
	out, err := wrapScript(src, "x.go", "example.com/blog")
	if err != nil {
		t.Fatal(err)
	}
	parses(t, out)
	// fmt and strconv are the script's, so neither is imported twice, and the
	// default's guard for them is gone with the default.
	if n := strings.Count(out, `"fmt"`); n != 1 {
		t.Errorf(`"fmt" imported %d times`, n)
	}
	if strings.Contains(out, "var _ = fmt.Sprint") || strings.Contains(out, "var _ = strconv.Itoa") {
		t.Error("guards kept for imports the script replaced")
	}
	if !strings.Contains(out, `sc "strconv"`) || !strings.Contains(out, `"sort"`) {
		t.Errorf("the script's imports are missing:\n%s", out)
	}
	if got := lineOf(t, out, "x.go", "func run()"); got != 9 {
		t.Errorf("func run is on line %d, want 9 (blanking must keep lines)", got)
	}
}

func TestWrapScriptRefusesWhatItCannotRun(t *testing.T) {
	cases := map[string]struct{ src, want string }{
		"other package": {"package tools\nfunc run() error { return nil }\n", "package tools"},
		"its own main":  {"func main() {}\nfunc run() error { return nil }\n", "declares main"},
		"no run":        {"func helper() {}\n", "no `func run() error`"},
		"broken func":   {"func run() error {\n\tx :=\n}\n", "expected"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := wrapScript(c.src, "x.go", "example.com/blog")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want it to mention %q", err, c.want)
			}
		})
	}
}

func TestRunnerNeedsAFileAndAnApp(t *testing.T) {
	var out bytes.Buffer
	if err := Runner(nil, &out); err == nil || !strings.Contains(out.String(), "Usage: bogie runner") {
		t.Errorf("no file: err = %v, out = %q", err, out.String())
	}
	out.Reset()
	if err := Runner([]string{"--help"}, &out); err != nil || !strings.Contains(out.String(), "Usage: bogie runner") {
		t.Errorf("--help: err = %v", err)
	}
	if err := Runner([]string{"no-such-file.go"}, &out); err == nil {
		t.Error("a missing file ran")
	}
}

func TestWrapScriptIgnoresTheBuildHeaderOfAFileInScript(t *testing.T) {
	// What bogie g script writes: a constraint, a package clause, run.
	decl := "//go:build ignore\n\npackage main\n\nfunc run() error {\n\tfmt.Println(1)\n\treturn nil\n}\n"
	// The same header over statements, as a hand-made file might have it.
	stmts := "//go:build ignore\n\nfmt.Println(1)\n"
	for name, src := range map[string]string{"declarations": decl, "statements": stmts} {
		out, err := wrapScript(src, "script/x.go", "example.com/blog")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		parses(t, out)
		if strings.Contains(out, "go:build") {
			t.Errorf("%s: the constraint reached the wrapper:\n%s", name, out)
		}
		if got := lineOf(t, out, "script/x.go", "fmt.Println(1)"); got != strings.Count(src[:strings.Index(src, "fmt.Println(1)")], "\n")+1 {
			t.Errorf("%s: fmt.Println(1) is on line %d of the wrapper, not where the file has it", name, got)
		}
	}
}

// The console's prompt goes to stdout and its errors to stderr; both must
// reach the terminal in the order they were written. That holds only when the
// child writes straight to the same file, not to a pipe a goroutine copies from.
func TestRunChildKeepsStdoutAndStderrInOrder(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = f, f
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()

	script := "for i in 1 2 3 4 5 6 7 8; do echo out$i; echo err$i >&2; done"
	if err := runChild(t.TempDir(), []string{"sh", "-c", script}, "test", false); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(f.Name())
	var want strings.Builder
	for i := 1; i <= 8; i++ {
		fmt.Fprintf(&want, "out%d\nerr%d\n", i, i)
	}
	if string(got) != want.String() {
		t.Errorf("stdout and stderr interleaved out of order:\n%s", got)
	}
}
