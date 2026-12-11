package commands

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/bogie-go/bogie/templates"
)

const consoleUsage = `Usage: bogie console [--echo] [--sql | --no-sql]      (alias: bogie c)

An interactive Go prompt with the app loaded: ctx, s (the store), q (the sqlc
queries), db (the pool) and the models package. State carries across lines.

    blog(dev):001> post, err := s.CreatePost(ctx, models.Post{Title: "Hi"})
    blog(dev):002> s.ListPosts(ctx, 20)

Type help at the prompt for each name with an example, and exit, quit or
Ctrl-D to leave.

Lines piped in are evaluated in order and their values printed, for a script
or a test:

    echo 's.ListPosts(ctx, 20)' | bogie console

It exits 1 when any line failed. --echo repeats each input line before its
result, for a transcript.

At a terminal the SQL each query runs is printed to stderr as it finishes, as a
Rails console does, with its duration and arguments:

      ListPosts (1.2ms)  SELECT id, title FROM posts LIMIT $1  [20]

--no-sql starts without it and --sql turns it on for piped input (default off,
so a script's stderr stays its own); both is an error. At the prompt, sql shows
whether it is on and sql off and sql on switch it. In production the arguments
are replaced by [redacted]. The store's queries need an app/boot.go with
WithQueryLog; for an older app, bogie app:update adds it (q and db are logged
regardless).

At a terminal the line is editable: Up and Down recall earlier lines (kept in
.bogie/console_history across sessions), Left and Right move, Ctrl-A and
Ctrl-E go to the start and end of the line, and Go is colored as you type and
in the values printed. Piped, redirected or with TERM=dumb it is plain text
with no escape codes; NO_COLOR (any value) keeps the editing and drops the
colors.

The interpreter is yaegi, a Go 1.21-era one: inferred generic calls, most of
slices and maps, min/max and range-over-func do not work in it. bogie runner
script/NAME.go (bogie g script NAME) compiles the same code as real Go, with
the same names loaded.

The first run builds a host program under .bogie/console, which takes a few
seconds (and fetches the interpreter and the line editor once); later runs
rebuild only what changed.
`

// What only the console needs, and the versions this tool pins. They are
// written into the host's own go.mod under .bogie/console (console_go.mod.tmpl),
// never the app's, so a fresh clone's `go mod tidy` has nothing of them to
// keep or drop and the deployed binary cannot link them. Bumping one is a
// change to this tool.
const (
	yaegiVersion    = "v0.16.3"
	readlineVersion = "v1.3.0"
)

// hostModule is what console_go.mod.tmpl is rendered with.
type hostModule struct {
	Name, Module, GoVersion, YaegiVersion, ReadlineVersion string
}

// Console handles `bogie console`.
func Console(args []string, out io.Writer) error {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			_, _ = fmt.Fprint(out, consoleUsage)
			return nil
		}
	}
	if err := checkSQLFlags(args); err != nil {
		return err
	}
	root, settings, err := devApp("console")
	if err != nil {
		return err
	}
	host := filepath.Join(root, devDir, "console")
	boot, err := os.ReadFile(filepath.Join(root, bootFile))
	if err != nil {
		return err
	}
	if err := buildConsoleHost(root, host, hostData{Settings: settings, QueryLog: bootHasQueryLog(boot)}, out); err != nil {
		return err
	}
	argv := append([]string{filepath.Join(host, "host"), "-bogie-version", Version()}, args...)
	return runChild(root, argv, "console", false)
}

// hostData is what console_main.go.tmpl is rendered with.
type hostData struct {
	Settings
	// QueryLog is whether the app's boot.go has WithQueryLog: the host is
	// compiled against it, so an app from v1.1.0 gets a host that does not
	// call it (and whose `s` queries are therefore not logged).
	QueryLog bool
}

// bootHasQueryLog reports whether boot (the app's app/boot.go) can log the
// store's queries.
func bootHasQueryLog(boot []byte) bool {
	return strings.Contains(string(boot), "func WithQueryLog(")
}

// checkSQLFlags fails early, before a host build, when --sql and --no-sql are
// both given; the host checks again for itself.
func checkSQLFlags(args []string) error {
	var on, off bool
	for _, a := range args {
		switch strings.TrimLeft(a, "-") {
		case "sql":
			on = true
		case "no-sql":
			off = true
		}
	}
	if on && off {
		return errors.New("console: --sql and --no-sql contradict each other: give one")
	}
	return nil
}

// symbolPackages are the import paths the console can call: what a session
// types against. `yaegi extract` writes a table for each, because an
// interpreter can only reach compiled code it has one for.
func symbolPackages(module string) []string {
	return []string{
		module + "/app/models",
		module + "/db/adapter",
		module + "/db/sqlc",
		"github.com/jackc/pgx/v5/pgtype",
		"github.com/jackc/pgx/v5/pgxpool",
	}
}

// symbolSources are the app's own directories whose Go files the symbols are
// read from; a change in one of them (a new model, a new store method) means
// the tables are out of date.
var symbolSources = []string{"app/models", "db/adapter", "db/sqlc"}

// symbolsKey identifies what the symbol tables and the host were built from:
// the module graph (the app's go.mod and go.sum, and the host's go.mod, which
// pins yaegi and the line editor), the Go toolchain,
// the packages extracted and the sources of the app's own among them. Equal
// keys mean the tables on disk are still right.
func symbolsKey(root, module, hostGoMod string) (string, error) {
	h := sha256.New()
	add := func(label string, b []byte) {
		// A hash's Write never fails.
		_, _ = fmt.Fprintf(h, "%s %d\n", label, len(b))
		_, _ = h.Write(b)
	}
	for _, name := range []string{"go.mod", "go.sum"} {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			return "", err
		}
		add(name, b)
	}
	add("host go.mod", []byte(hostGoMod))
	add("go", []byte(goVersion(root)))
	add("packages", []byte(strings.Join(symbolPackages(module), "\n")))
	for _, dir := range symbolSources {
		files, err := filepath.Glob(filepath.Join(root, dir, "*.go"))
		if err != nil {
			return "", err
		}
		sort.Strings(files)
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				return "", err
			}
			add(filepath.ToSlash(dir+"/"+filepath.Base(f)), b)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// extractedHeader starts every file `yaegi extract` writes, which is how stale
// ones are told from the host's own.
const extractedHeader = "// Code generated by 'yaegi extract"

// goDirective is the app's `go 1.x` line, which the host module must not be
// older than.
var goDirective = regexp.MustCompile(`(?m)^go\s+(\S+)\s*$`)

// hostGoMod renders the host's go.mod for this app.
func hostGoMod(root string, settings Settings) ([]byte, error) {
	mod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return nil, err
	}
	m := goDirective.FindSubmatch(mod)
	if m == nil {
		return nil, errors.New("console: go.mod has no go directive")
	}
	return renderDev("console_go.mod.tmpl", hostModule{
		Name: settings.Name, Module: settings.Module, GoVersion: string(m[1]),
		YaegiVersion: yaegiVersion, ReadlineVersion: readlineVersion,
	})
}

// goHost runs the go command in dir, outside any go.work, and returns its
// combined output as the error when it fails.
func goHost(dir string, args ...string) error {
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go %s failed:\n%s", strings.Join(args, " "), b)
	}
	return nil
}

// buildConsoleHost makes .bogie/console current: the host's sources and
// go.mod, the module graph and symbol tables if their key changed, and the
// binary. The host is a module of its own (so the line editor and the
// interpreter are pinned in .bogie/, not in the app's go.mod), and the app is
// a `replace` away on disk.
func buildConsoleHost(root, host string, data hostData, out io.Writer) error {
	settings := data.Settings
	say := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format, a...) }

	main, err := renderDev("console_main.go.tmpl", data)
	if err != nil {
		return err
	}
	gomod, err := hostGoMod(root, settings)
	if err != nil {
		return err
	}
	if err := writeIfChanged(filepath.Join(host, "main.go"), main); err != nil {
		return err
	}
	// The loop and its colors are packages in the tool's tests and package main here.
	for _, name := range []string{"repl.go", "highlight.go", "help.go", "sqllog.go"} {
		src, err := templates.Dev.ReadFile("console/" + name)
		if err != nil {
			return err
		}
		src = []byte(strings.Replace(string(src), "package console\n", "package main\n", 1))
		if err := writeIfChanged(filepath.Join(host, name), src); err != nil {
			return err
		}
	}

	key, err := symbolsKey(root, settings.Module, string(gomod))
	if err != nil {
		return err
	}
	keyFile := filepath.Join(host, "symbols.key")
	if old, err := os.ReadFile(keyFile); err != nil || string(old) != key {
		say("%12s  the console's modules and symbols (a few seconds; cached until the models, store or go.mod change)\n", "resolve")
		// go.mod is written from the template and then tidied, which adds
		// what its imports need at the versions the app's own graph selects.
		if err := os.WriteFile(filepath.Join(host, "go.mod"), gomod, 0o644); err != nil {
			return err
		}
		_ = os.Remove(filepath.Join(host, "go.sum"))
		if err := goHost(host, "mod", "tidy"); err != nil {
			return fmt.Errorf("console: %w", err)
		}
		if err := extractSymbols(host, settings.Module); err != nil {
			return err
		}
		if err := os.WriteFile(keyFile, []byte(key), 0o644); err != nil {
			return err
		}
	}

	if err := goHost(host, "build", "-o", "host", "."); err != nil {
		return fmt.Errorf("console: building the host: %w", err)
	}
	return nil
}

// extractSymbols replaces the symbol tables in host with fresh ones.
func extractSymbols(host, module string) error {
	old, _ := filepath.Glob(filepath.Join(host, "*.go"))
	for _, f := range old {
		if head, err := os.ReadFile(f); err == nil && strings.HasPrefix(string(head), extractedHeader) {
			if err := os.Remove(f); err != nil {
				return err
			}
		}
	}
	// The yaegi the host's go.mod pins, run as its tool; -name main puts the
	// tables in the host's own package.
	argv := append([]string{"tool", "yaegi", "extract", "-name", "main"}, symbolPackages(module)...)
	if err := goHost(host, argv...); err != nil {
		return fmt.Errorf("console: yaegi extract: %w", err)
	}
	return nil
}
