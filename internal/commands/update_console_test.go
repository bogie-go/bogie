package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bogie-go/bogie/internal/scaffold"
	"github.com/bogie-go/bogie/templates"
)

// goMod160 is the shape a160fb9 generated: yaegi an indirect requirement and
// a tool, with a comment saying so.
const goMod160 = `module example.com/blog

go 1.26.0

require (
	github.com/gin-gonic/gin v1.12.0
	github.com/pressly/goose/v3 v3.27.3
)

require (
	github.com/spf13/cast v1.6.0 // indirect
	github.com/traefik/yaegi v0.16.3 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)

// Pinned here so a fresh clone needs only Go: ` + "`go tool goose`" + `, ` + "`go tool" + `
// sqlc` + "`" + ` and the live reload ` + "`bogie server`" + ` uses.
//
// yaegi is the interpreter behind ` + "`bogie console`" + `. It is a tool, not an
// import: no package of the app imports it, so the binary that is built and
// deployed never links it. Only the console host ` + "`bogie console`" + ` generates
// under .bogie/console (gitignored, kept out of the image) does.
tool (
	github.com/air-verse/air
	github.com/pressly/goose/v3/cmd/goose
	github.com/traefik/yaegi/cmd/yaegi
)
`

func TestDropYaegiFromAnA160fb9GoMod(t *testing.T) {
	out, what := dropYaegi([]byte(goMod160))
	got := string(out)
	if strings.Join(what, "|") != "require github.com/traefik/yaegi|tool github.com/traefik/yaegi/cmd/yaegi" {
		t.Errorf("removed %q", what)
	}
	if strings.Contains(got, "yaegi") {
		t.Errorf("yaegi is still named:\n%s", got)
	}
	for _, keep := range []string{
		"github.com/spf13/cast v1.6.0 // indirect", "gopkg.in/yaegi", "github.com/air-verse/air\n",
		"github.com/pressly/goose/v3/cmd/goose\n", "Pinned here so a fresh clone", "tool (\n",
		"The interpreter and line editor behind `bogie console` are not here",
	} {
		if keep == "gopkg.in/yaegi" {
			continue
		}
		if !strings.Contains(got, keep) {
			t.Errorf("lost %q:\n%s", keep, got)
		}
	}
	// What the template says now, with the "//" that sets it off.
	if !strings.Contains(got, "were generated with.\n//\n// The interpreter") && !strings.Contains(got, "uses.\n//\n// The interpreter") {
		t.Errorf("the replacement comment is not set off from the one above:\n%s", got)
	}
	// A second run finds nothing.
	again, what2 := dropYaegi(out)
	if len(what2) != 0 || string(again) != got {
		t.Errorf("not idempotent: %q", what2)
	}
}

func TestDropYaegiOtherShapes(t *testing.T) {
	// One-line forms, and a tool block with nothing else in it.
	src := "module m\n\ngo 1.26\n\nrequire github.com/traefik/yaegi v0.16.3\n\nrequire github.com/other/x v1.0.0\n\ntool github.com/traefik/yaegi/cmd/yaegi\n\ntool (\n\tgithub.com/traefik/yaegi/cmd/yaegi\n)\n"
	out, what := dropYaegi([]byte(src))
	if len(what) != 3 {
		t.Errorf("removed %q", what)
	}
	if want := "module m\n\ngo 1.26\n\n\nrequire github.com/other/x v1.0.0\n\n\n"; string(out) != want {
		t.Errorf("got %q, want %q", out, want)
	}
	// A module that merely starts with the name, and a go.mod with no yaegi,
	// are left as they are.
	for _, src := range []string{
		"module m\n\nrequire github.com/traefik/yaegi-extras v1.0.0\n\ntool github.com/traefik/yaegi-extras/cmd/x\n",
		"module m\n\ngo 1.26\n",
	} {
		if out, what := dropYaegi([]byte(src)); len(what) != 0 || string(out) != src {
			t.Errorf("changed %q: %q %q", src, out, what)
		}
	}
}

func TestIgnoreEditsAddTheDevDirectoryOnceAndOnlyWhenMissing(t *testing.T) {
	files := map[string][]byte{
		".gitignore":    []byte("/bin/*\n/tmp/"), // no final newline, as an editor may leave it
		".dockerignore": []byte("bin/\n.git/\n"),
	}
	edits := ignoreEdits(files)
	if len(edits) != 2 {
		t.Fatalf("edits = %v", edits)
	}
	for _, e := range edits {
		if e.op != opInsert {
			t.Errorf("%s: op %s", e.path, e.op)
		}
		files[e.path] = e.content
	}
	if g := string(files[".gitignore"]); !strings.HasPrefix(g, "/bin/*\n/tmp/\n") || !strings.HasSuffix(g, "/.bogie/\n") {
		t.Errorf(".gitignore:\n%s", g)
	}
	if d := string(files[".dockerignore"]); !strings.HasPrefix(d, "bin/\n.git/\n") || !strings.HasSuffix(d, "\n.bogie/\n") {
		t.Errorf(".dockerignore:\n%s", d)
	}
	// Idempotent: a second pass has nothing to add.
	if again := ignoreEdits(files); len(again) != 0 {
		t.Errorf("second pass: %v", again)
	}
}

func TestIgnoreEditsRespectTheUsersSpelling(t *testing.T) {
	for _, line := range []string{"/.bogie/", ".bogie/", "/.bogie", ".bogie", "  .bogie/  "} {
		files := map[string][]byte{".gitignore": []byte("a\n" + line + "\nb\n"), ".dockerignore": []byte(line + "\n")}
		if edits := ignoreEdits(files); len(edits) != 0 {
			t.Errorf("%q already ignores it, got %v", line, edits)
		}
	}
	// A file the app does not have is not created; one in conflict is not touched.
	files := map[string][]byte{".gitignore": []byte("<<<<<<< yours\nx\n=======\ny\n>>>>>>> bogie v2\n")}
	if edits := ignoreEdits(files); len(edits) != 0 {
		t.Errorf("edited a conflicted or absent file: %v", edits)
	}
}

func consoleEditsApp(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range map[string]string{
		"go.mod":        goMod160,
		".gitignore":    "/bin/*\n",
		".dockerignore": "bin/\n",
		"main.go":       "package main\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestConsoleEditsPretendWritesNothingAndARunIsIdempotent(t *testing.T) {
	root := consoleEditsApp(t)
	ours := map[string][]byte{".gitignore": []byte("/bin/*\n"), ".dockerignore": []byte("bin/\n")}
	var out strings.Builder
	say := func(f string, a ...any) { out.WriteString(strings.TrimSpace(sprintf(f, a...)) + "\n") }

	if err := consoleEdits(root, nil, ours, false, say); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"insert  .gitignore: /.bogie/", "insert  .dockerignore: .bogie/",
		"remove  go.mod: require github.com/traefik/yaegi", "remove  go.mod: tool github.com/traefik/yaegi/cmd/yaegi",
	} {
		if !strings.Contains(squeeze(out.String()), want) {
			t.Errorf("--pretend report lacks %q:\n%s", want, out.String())
		}
	}
	if b, _ := os.ReadFile(filepath.Join(root, "go.mod")); string(b) != goMod160 {
		t.Error("--pretend wrote go.mod")
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".gitignore")); string(b) != "/bin/*\n" {
		t.Error("--pretend wrote .gitignore")
	}

	// A real run writes them...
	out.Reset()
	if err := consoleEdits(root, nil, ours, true, say); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "go.mod")); strings.Contains(string(b), "yaegi") {
		t.Errorf("go.mod still has yaegi:\n%s", b)
	}
	g, _ := os.ReadFile(filepath.Join(root, ".gitignore"))
	d, _ := os.ReadFile(filepath.Join(root, ".dockerignore"))
	if !strings.Contains(string(g), "/.bogie/") || !strings.Contains(string(d), ".bogie/") {
		t.Errorf("ignore files: %q %q", g, d)
	}
	// ...and the next run, which reads what is on disk now, has nothing to say.
	out.Reset()
	ours = map[string][]byte{".gitignore": g, ".dockerignore": d}
	if err := consoleEdits(root, nil, ours, true, say); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Errorf("a second run said:\n%s", out.String())
	}
}

func TestConsoleEditsPlanAgainstWhatTheMergeLeaves(t *testing.T) {
	// The merge already puts the line in .gitignore: nothing to add on top.
	root := consoleEditsApp(t)
	ours := map[string][]byte{".gitignore": []byte("/bin/*\n"), ".dockerignore": []byte("bin/\n.bogie/\n")}
	results := []result{{path: ".gitignore", op: opUpdated, content: []byte("/bin/*\n/.bogie/\n")}}
	var out strings.Builder
	if err := consoleEdits(root, results, ours, false, func(f string, a ...any) { out.WriteString(sprintf(f, a...)) }); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "ignore") {
		t.Errorf("the ignore files were reported again:\n%s", out.String())
	}
}

func TestConsoleEditsKeepYaegiAnAppImports(t *testing.T) {
	root := consoleEditsApp(t)
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n\nimport _ \"github.com/traefik/yaegi/interp\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := consoleEdits(root, nil, map[string][]byte{}, true, func(f string, a ...any) { out.WriteString(sprintf(f, a...)) }); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "go.mod")); string(b) != goMod160 || !strings.Contains(out.String(), "skip") {
		t.Errorf("go.mod changed although the app imports yaegi:\n%s", out.String())
	}
}

func TestConsolePreflightNamesWhatAnOldAppLacks(t *testing.T) {
	root := consoleApp(t)
	t.Chdir(root)
	for _, d := range []string{"app/models", "db/adapter", "db/sqlc"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	try := func() string {
		_, _, err := devApp("console")
		if err == nil {
			return ""
		}
		return err.Error()
	}
	if got := try(); !strings.Contains(got, "no app/boot.go") || !strings.Contains(got, "app:update") {
		t.Errorf("no boot.go: %q", got)
	}
	edit(t, root, "app/boot.go", "package app\n\nfunc Boot() {}\n")
	if got := try(); !strings.Contains(got, "WithLogger") || !strings.Contains(got, "app:update") {
		t.Errorf("a160fb9's boot.go: %q", got)
	}
	edit(t, root, "app/boot.go", "package app\n\n<<<<<<< yours\nfunc WithLogger() {}\n=======\n>>>>>>> bogie v2\n")
	if got := try(); !strings.Contains(got, "conflict markers") {
		t.Errorf("conflicted boot.go: %q", got)
	}
	edit(t, root, "app/boot.go", "package app\n\nfunc WithLogger() {}\n")
	if got := try(); got != "" {
		t.Errorf("a current app: %q", got)
	}
	if err := os.RemoveAll(filepath.Join(root, "db/sqlc")); err != nil {
		t.Fatal(err)
	}
	if got := try(); !strings.Contains(got, "db/sqlc") {
		t.Errorf("an app before v0.5.0: %q", got)
	}
}

func sprintf(f string, a ...any) string { return fmt.Sprintf(f, a...) }

// squeeze collapses the report's column padding, so a test can say "insert  x".
func squeeze(s string) string {
	for strings.Contains(s, "   ") {
		s = strings.ReplaceAll(s, "   ", "  ")
	}
	return s
}

// An app generated by v1.1.0 has neither app.WithQueryLog nor adapter.WithQueryLog.
// The 3-way merge (base v1.1.0, theirs this version) must bring both in,
// untouched files outright and edited ones merged without conflict.
func TestAppUpdateBringsQueryLogToAV110App(t *testing.T) {
	theirsDir := t.TempDir()
	vars := scaffold.Vars{Name: "blog", Module: "example.com/blog", EnvPrefix: "BLOG", Mascot: templates.MascotDataURI()}
	if _, err := scaffold.Render(templates.App, "app", theirsDir, vars, scaffold.Options{}); err != nil {
		t.Fatal(err)
	}
	theirs, err := readTree(theirsDir)
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join("testdata", "v1.1.0", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	files := map[string]string{"app/boot.go": "boot.go.txt", "db/adapter/store.go": "store.go.txt"}
	// User edits: a method appended to the store, a comment changed in Boot.
	edit := map[string]func(string) string{
		"db/adapter/store.go": func(s string) string { return s + "\n// Mine is a hand-written method.\nfunc (s *Store) Mine() {}\n" },
		"app/boot.go": func(s string) string {
			return strings.Replace(s, "// Close releases the connections Boot opened.", "// Close releases what Boot opened (my wording).", 1)
		},
	}
	for _, edited := range []bool{false, true} {
		base, ours := map[string][]byte{}, map[string][]byte{}
		for path, fixture := range files {
			base[path] = read(fixture)
			ours[path] = read(fixture)
			if edited {
				ours[path] = []byte(edit[path](string(ours[path])))
			}
		}
		results, err := merge(ours, base, theirs, "v1.1.0", "current")
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]result{}
		for _, r := range results {
			got[r.path] = r
		}
		for path := range files {
			r := got[path]
			want := opUpdated
			if edited {
				want = opMerged
			}
			if r.op != want {
				t.Errorf("edited=%v %s: %s, want %s", edited, path, r.op, want)
			}
			if strings.Contains(string(r.content), "<<<<<<<") || !strings.Contains(string(r.content), "func WithQueryLog(") {
				t.Errorf("edited=%v %s: not merged cleanly with WithQueryLog:\n%s", edited, path, r.content)
			}
			if !strings.Contains(string(r.content), "func WithQueryObserver(") {
				t.Errorf("edited=%v %s: not merged cleanly with WithQueryObserver:\n%s", edited, path, r.content)
			}
		}
		if edited && (!strings.Contains(string(got["db/adapter/store.go"].content), "func (s *Store) Mine()") ||
			!strings.Contains(string(got["app/boot.go"].content), "(my wording)")) {
			t.Error("the user's own edits did not survive the merge")
		}
	}
}
