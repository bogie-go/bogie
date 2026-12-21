package commands

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/bogie-go/bogie/internal/markers"
)

const doctorUsage = `Usage: bogie doctor

Checks that the app still has what the generators rely on: every bogie:
marker exactly once, the pinned tools in go.mod, the files the layout needs,
and every controller and namespace registered. One line per check; exits 1
if any failed. It does not check Docker or Postgres.

Run it from anywhere inside the app (found by its bogie.toml).
`

// WantsHelp reports whether args ask for a command's help (-h, --help or
// help as the first argument), so a command that needs an app can answer
// before it looks for one, from anywhere.
func WantsHelp(args []string) bool {
	return len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help")
}

// Doctor checks that the app still has what the generators rely on: the
// markers, exactly once each; the pinned tools; the files the layout needs;
// and that every controller and namespace is registered. One line per
// check, exit 1 if any failed.
func Doctor(args []string, out io.Writer) error {
	if WantsHelp(args) {
		_, _ = fmt.Fprint(out, doctorUsage)
		return nil
	}
	if len(args) > 0 {
		return fmt.Errorf("doctor: takes no arguments (bogie doctor -h)")
	}
	root, err := appRoot(".")
	if err != nil {
		return err
	}
	failed := 0
	check := func(name string, err error) {
		if err == nil {
			_, _ = fmt.Fprintf(out, "%6s  %s\n", "ok", name)
			return
		}
		failed++
		_, _ = fmt.Fprintf(out, "%6s  %s: %v\n", "FAIL", name, err)
	}
	read := func(rel string) ([]byte, error) { return os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) }
	exists := func(rel string) error {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			return fmt.Errorf("missing")
		}
		return nil
	}

	check("bogie.toml", exists(Marker))

	markerFiles := []struct{ file, marker string }{
		{"app/controllers/application.go", "controllers"},
		{"app/application.go", "boot"},
		{"app/application.go", "wire"},
		{"app/application.go", "close"},
		{"app/controllers/routes.go", "middleware"},
		{"app/controllers/routes.go", "routes"},
		{"config/config.go", "config"},
		{"config/config.go", "defaults"},
		{"config/config.go", "validate"},
		{"main.go", "commands"},
		{"db/seeds/seeds.go", "seeds"},
	}
	if exists("app/jobs/jobs.go") == nil {
		markerFiles = append(markerFiles, struct{ file, marker string }{"app/jobs/jobs.go", "jobs"})
	}
	// A namespace package carries the same two markers as the root.
	for _, d := range namespaceDirs(root) {
		rel := "app/controllers/" + filepath.Base(d) + "/"
		markerFiles = append(markerFiles,
			struct{ file, marker string }{rel + "server.go", "controllers"},
			struct{ file, marker string }{rel + "routes.go", "routes"})
	}
	for _, m := range markerFiles {
		src, err := read(m.file)
		if err == nil {
			err = markers.Check(src, m.file, m.marker)
		}
		check("marker bogie:"+m.marker+" in "+m.file, err)
	}

	// app/jobs/jobs.go without its wiring is a half-enabled app: `bogie g job`
	// skips enabling once the file exists, so only this says what is missing.
	if exists("app/jobs/jobs.go") == nil {
		if s, err := readSettings(root); err == nil {
			gaps := jobsWiringGaps(root, s.Module)
			for _, g := range gaps {
				check(g.name, fmt.Errorf("%s", g.fix))
			}
			if len(gaps) == 0 {
				check("jobs wiring (main.go, app/application.go, bogie.toml)", nil)
			}
		}
	}

	gomod, _ := read("go.mod")
	tools := []string{"github.com/pressly/goose/v3/cmd/goose", "github.com/sqlc-dev/sqlc/cmd/sqlc", "github.com/bogie-go/credentials/cmd/credentials"}
	// Live reload is opt-out: the tool is expected only where its config is,
	// so an app that deleted .air.toml is not nagged about a tool it removed
	// on purpose, and one that kept it is told when `go mod tidy` has not run.
	if exists(airConfig) == nil {
		tools = append(tools, airModule)
	}
	// And bin/dev's, where its Procfile is.
	if exists(procfile) == nil {
		tools = append(tools, goremanModule)
	}
	for _, tool := range tools {
		var err error
		if !slices.Contains(toolDirectives(gomod), tool) {
			err = fmt.Errorf("not under the tool directive in go.mod")
		}
		check("tool "+tool[strings.LastIndex(tool, "/")+1:], err)
	}

	for _, f := range []string{"db/sqlc.yaml", "db/db.go", "bin/ci", "docker-compose.yml", "AGENTS.md"} {
		check(f, exists(f))
	}
	// Recipes append WithQueryObserver through bootOpts; an app that has
	// not picked up the hook cannot compile that insert.
	for _, f := range []string{"app/boot.go", "db/adapter/store.go"} {
		src, err := read(f)
		if err == nil && !bytes.Contains(src, []byte("func WithQueryObserver(")) {
			err = fmt.Errorf("missing WithQueryObserver; run bogie app:update")
		}
		check("WithQueryObserver in "+f, err)
	}
	if err := exists("config/master.key"); err != nil {
		check("config/master.key", fmt.Errorf("missing; development reads the environment only until someone copies it over"))
	} else {
		check("config/master.key", nil)
	}

	// Every controller must be constructed in app/application.go and
	// mounted: a plain one (app/controllers/<name>_controller.go) on the root
	// Server, a namespace package (app/controllers/<ns>_controllers/) on the
	// root too, and a controller inside a namespace on that namespace's
	// Server, in its routes.go. A mount with no construction is a nil
	// controller whose first request panics; a construction with no mount
	// serves nothing.
	type registration struct {
		label     string
		construct string // what app/application.go assigns, after "server."
		mountIn   string // the routes.go that must call SetupRoutes on it
		mount     string // the field SetupRoutes is called on, after "s."
	}
	var regs []registration
	plain, _ := filepath.Glob(filepath.Join(root, "app", "controllers", "*_controller.go"))
	for _, f := range plain {
		name := strings.TrimSuffix(filepath.Base(f), "_controller.go")
		field := camelField(name)
		regs = append(regs, registration{"controller " + name, field, "app/controllers/routes.go", field})
	}
	for _, d := range namespaceDirs(root) {
		ns := strings.TrimSuffix(filepath.Base(d), "_controllers")
		nsField := camelField(ns)
		regs = append(regs, registration{"namespace " + ns, nsField, "app/controllers/routes.go", nsField})
		inner, _ := filepath.Glob(filepath.Join(d, "*_controller.go"))
		for _, f := range inner {
			name := strings.TrimSuffix(filepath.Base(f), "_controller.go")
			field := camelField(name)
			regs = append(regs, registration{"controller " + ns + "/" + name, nsField + "." + field, "app/controllers/" + filepath.Base(d) + "/routes.go", field})
		}
	}
	wiring, _ := read("app/application.go")
	for _, r := range regs {
		routes, _ := read(r.mountIn)
		var err error
		switch {
		case !regexp.MustCompile(`\bserver\.` + regexp.QuoteMeta(r.construct) + `\s*=`).Match(wiring):
			err = fmt.Errorf("not constructed in app/application.go (expected server.%s = ... above // bogie:wire)", r.construct)
		case !regexp.MustCompile(`\bs\.` + regexp.QuoteMeta(r.mount) + `\.SetupRoutes\(`).Match(routes):
			err = fmt.Errorf("not mounted in %s (expected s.%s.SetupRoutes above // bogie:routes)", r.mountIn, r.mount)
		}
		check(r.label+" registered", err)
	}

	if failed > 0 {
		return fmt.Errorf("doctor: %d check(s) failed", failed)
	}
	_, _ = fmt.Fprintln(out, "\nAll checks passed.")
	return nil
}

// namespaceDirs are the namespace packages, app/controllers/<ns>_controllers/.
func namespaceDirs(root string) []string {
	dirs, _ := filepath.Glob(filepath.Join(root, "app", "controllers", "*_controllers"))
	return dirs
}

func camelField(snake string) string {
	parts := strings.Split(snake, "_")
	for i, p := range parts {
		if p != "" {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, "")
}
