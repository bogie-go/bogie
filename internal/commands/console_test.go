package commands

import (
	"bytes"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bogie-go/bogie/templates"
)

// consoleApp is the least of an app the key reads.
func consoleApp(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range map[string]string{
		Marker:                    "bogie = \"1.0.0\"\nname = \"blog\"\nmodule = \"blog\"\n",
		"go.mod":                  "module blog\n\ngo 1.26\n",
		"go.sum":                  "a h1:x\n",
		"app/models/post.go":      "package models\n",
		"app/models/post_test.go": "package models\n",
		"db/adapter/store.go":     "package adapter\n",
		"db/sqlc/db.go":           "package sqlc\n",
		"app/controllers/c.go":    "package controllers\n",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func key(t *testing.T, root string) string {
	t.Helper()
	k, err := symbolsKey(root, "blog", "module bogie.local/console\n")
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func edit(t *testing.T, root, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSymbolsKeyChangesWithWhatTheTablesAreBuiltFrom(t *testing.T) {
	root := consoleApp(t)
	base := key(t, root)
	if key(t, root) != base {
		t.Fatal("the key is not stable")
	}
	for _, name := range []string{"go.mod", "go.sum", "app/models/post.go", "db/adapter/store.go", "db/sqlc/db.go"} {
		before := key(t, root)
		old, _ := os.ReadFile(filepath.Join(root, name))
		edit(t, root, name, string(old)+"\n// changed\n")
		if key(t, root) == before {
			t.Errorf("editing %s did not change the key", name)
		}
	}
}

func TestSymbolsKeyIgnoresWhatTheTablesDoNotHold(t *testing.T) {
	root := consoleApp(t)
	base := key(t, root)
	edit(t, root, "app/models/post_test.go", "package models\n// a new spec\n")
	edit(t, root, "app/controllers/c.go", "package controllers\n// a new handler\n")
	if key(t, root) != base {
		t.Error("a test file or a controller changed the key: the tables would be rebuilt for nothing")
	}
}

func TestConsoleExplainsWhatAnOlderAppLacks(t *testing.T) {
	root := consoleApp(t)
	t.Chdir(root)
	var out strings.Builder
	err := Console(nil, &out)
	if err == nil || !strings.Contains(err.Error(), "app:update") {
		t.Errorf("no app/boot.go: err = %v, want it to point at bogie app:update", err)
	}
}

func TestSymbolPackagesAreTheAppsOwnPlusWhatTheirTypesNeed(t *testing.T) {
	got := strings.Join(symbolPackages("blog"), " ")
	for _, want := range []string{"blog/app/models", "blog/db/adapter", "blog/db/sqlc", "pgx/v5/pgtype"} {
		if !strings.Contains(got, want) {
			t.Errorf("%s is not extracted: %s", want, got)
		}
	}
}

// The host and the runner's wrapper are rendered from templates, so a typo in
// one would only show when a developer runs the command. They must at least
// be Go, and say the app's own names.
func TestDevTemplatesRenderToGo(t *testing.T) {
	settings := Settings{Name: "blog", Module: "example.com/blog"}
	for _, name := range []string{"console_main.go.tmpl", "runner_main.go.tmpl"} {
		out, err := renderDev(name, hostData{Settings: settings, QueryLog: true})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := parser.ParseFile(token.NewFileSet(), name, out, 0); err != nil {
			t.Errorf("%s does not parse: %v", name, err)
		}
		if !strings.Contains(string(out), `"example.com/blog/app"`) {
			t.Errorf("%s does not boot through the app's own package", name)
		}
	}
}

// bin/ci runs gofmt over the generated app, including the rendered host, so
// both variants of every dev template must come out gofmt-clean.
func TestDevTemplatesRenderGofmtClean(t *testing.T) {
	settings := Settings{Name: "blog", Module: "example.com/blog"}
	for _, name := range []string{"console_main.go.tmpl", "runner_main.go.tmpl"} {
		for _, queryLog := range []bool{true, false} {
			out, err := renderDev(name, hostData{Settings: settings, QueryLog: queryLog})
			if err != nil {
				t.Fatalf("%s (QueryLog %v): %v", name, queryLog, err)
			}
			want, err := format.Source(out)
			if err != nil {
				t.Fatalf("%s (QueryLog %v) does not format: %v", name, queryLog, err)
			}
			if !bytes.Equal(out, want) {
				t.Errorf("%s (QueryLog %v) is not gofmt-clean", name, queryLog)
			}
		}
	}
}

// The line editor and the interpreter are pinned in the host's go.mod, which
// replaces the app with the working tree; the app's own go.mod never has them.
func TestHostGoModPinsWhatOnlyTheConsoleNeeds(t *testing.T) {
	root := consoleApp(t)
	out, err := hostGoMod(root, Settings{Name: "blog", Module: "example.com/blog"})
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, want := range []string{
		"go 1.26\n",
		"example.com/blog v0.0.0",
		"replace example.com/blog => ../..",
		"github.com/reeflective/readline " + readlineVersion,
		"github.com/traefik/yaegi " + yaegiVersion,
		"tool github.com/traefik/yaegi/cmd/yaegi",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("host go.mod lacks %q:\n%s", want, got)
		}
	}
}

func TestAppGoModDoesNotMentionTheConsoleLibraries(t *testing.T) {
	src, err := templates.App.ReadFile("app/go.mod.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	for _, lib := range []string{"yaegi", "readline", "liner", "chroma"} {
		if strings.Contains(string(src), lib) {
			t.Errorf("the app's go.mod template mentions %s: the console's libraries belong to the host module", lib)
		}
	}
}

// Start-up is quiet, like a Rails console: the host boots with no
// configuration summary and its own logger, and reports only what a person
// needs (the opening line, migrations applied).
func TestConsoleHostBootsQuietly(t *testing.T) {
	out, err := renderDev("console_main.go.tmpl", hostData{Settings: Settings{Name: "blog", Module: "example.com/blog"}, QueryLog: true})
	if err != nil {
		t.Fatal(err)
	}
	src := string(out)
	for _, want := range []string{
		"app.Boot(ctx, nil, app.WithLogger(log), app.WithQueryLog(qlog.Log))",
		`"Loading %s environment (Bogie %s, blog)\n"`,
		`Type "help" for help.`,
		"slog.LevelWarn",
		`Label: "blog(" + EnvShort(core.Config.Env) + ")"`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("the host lacks %q", want)
		}
	}
	for _, bad := range []string{"configOut", "os.Stderr, interactive", "PrintTo", "Interpreted by yaegi"} {
		if strings.Contains(src, bad) {
			t.Errorf("the host still has %q: start-up is not quiet", bad)
		}
	}
}

func TestBootTakesALoggerOption(t *testing.T) {
	src, err := templates.App.ReadFile("app/app/boot.go.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "func WithLogger(") || !strings.Contains(string(src), "opts ...BootOption") {
		t.Error("app.Boot has no logger option")
	}
	// The server still prints the configuration summary and uses the default
	// logger; recipes append BootOptions through bootOpts above bogie:boot.
	app, _ := templates.App.ReadFile("app/app/application.go.tmpl")
	if !strings.Contains(string(app), "Boot(ctx, os.Stderr, bootOpts...)") {
		t.Error("the server no longer boots with the configuration summary")
	}
	if !strings.Contains(string(app), "// bogie:boot") {
		t.Error("the server has no bogie:boot slot for recipe BootOptions")
	}
}

// An app from v1.1.0 has no app.WithQueryLog, and the host is compiled
// against its boot.go: the host must not name it, must say why `s` is not
// logged, and must still log q and db.
func TestConsoleHostWithoutQueryLogSkipsItAndSaysSo(t *testing.T) {
	data := hostData{Settings: Settings{Name: "blog", Module: "example.com/blog"}}
	out, err := renderDev("console_main.go.tmpl", data)
	if err != nil {
		t.Fatal(err)
	}
	src := string(out)
	if _, err := parser.ParseFile(token.NewFileSet(), "main.go", out, 0); err != nil {
		t.Fatalf("does not parse: %v", err)
	}
	if strings.Contains(src, "app.WithQueryLog(") {
		t.Error("the host calls app.WithQueryLog, which an un-updated app lacks")
	}
	for _, want := range []string{"run bogie app:update", "poolTracer{log: qlog.Log}"} {
		if !strings.Contains(src, want) {
			t.Errorf("the host lacks %q", want)
		}
	}
	// The two renderings differ, so go build sees the change and the cached
	// binary is rebuilt when app:update adds WithQueryLog.
	data.QueryLog = true
	with, _ := renderDev("console_main.go.tmpl", data)
	if string(with) == src {
		t.Error("the host does not depend on QueryLog")
	}
}

func TestBootHasQueryLogDetection(t *testing.T) {
	v110, err := os.ReadFile("testdata/v1.1.0/boot.go.txt")
	if err != nil {
		t.Fatal(err)
	}
	if bootHasQueryLog(v110) {
		t.Error("v1.1.0's boot.go has no WithQueryLog")
	}
	cur, err := templates.App.ReadFile("app/app/boot.go.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	if !bootHasQueryLog(cur) {
		t.Error("the current boot.go template has no WithQueryLog")
	}
}

func TestBootHasQueryObserver(t *testing.T) {
	cur, err := templates.App.ReadFile("app/app/boot.go.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	want := "func WithQueryObserver(fn func(ctx context.Context, sql string, args []any, d time.Duration, err error)) BootOption"
	if !strings.Contains(string(cur), want) {
		t.Errorf("boot.go.tmpl lacks %q", want)
	}
	store, err := templates.App.ReadFile("app/db/adapter/store.go.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	adapterWant := "func WithQueryObserver(fn func(ctx context.Context, sql string, args []any, d time.Duration, err error)) OpenOption"
	if !strings.Contains(string(store), adapterWant) {
		t.Errorf("store.go.tmpl lacks %q", adapterWant)
	}
}

func TestConsoleSQLFlagsBothIsAnError(t *testing.T) {
	for _, args := range [][]string{{"--sql", "--no-sql"}, {"-no-sql", "--echo", "-sql"}} {
		if err := checkSQLFlags(args); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
	for _, args := range [][]string{nil, {"--sql"}, {"--no-sql", "--echo"}} {
		if err := checkSQLFlags(args); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
}

// What the host gets copied beside it must include the SQL log, and the
// usage must name the flags.
func TestConsoleCopiesTheSQLLogAndDocumentsItsFlags(t *testing.T) {
	if _, err := templates.Dev.ReadFile("console/sqllog.go"); err != nil {
		t.Errorf("sqllog.go is not embedded: %v", err)
	}
	for _, want := range []string{"--no-sql", "--sql", "sql off", "[redacted]"} {
		if !strings.Contains(consoleUsage, want) {
			t.Errorf("usage lacks %q", want)
		}
	}
}
