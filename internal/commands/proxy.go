package commands

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/bogie-go/bogie/internal/scaffold"
)

// Marker is the file that says "this directory is a generated app". Written
// by `bogie new`, read by every command that runs inside an app.
const Marker = "bogie.toml"

// ExitError carries a child's exit status up to main, which exits with it.
type ExitError struct{ Code int }

func (e *ExitError) Error() string { return fmt.Sprintf("exit status %d", e.Code) }

// Proxy runs one of the generated app's own commands. The runtime commands
// belong to the app's binary, which also runs in the deployed container; the
// tool adds the colon spelling and finds the app from any subdirectory.
func Proxy(command string, args []string, out io.Writer) error {
	root, err := appRoot(".")
	if err != nil {
		return err
	}
	steps, err := plan(command, args)
	if err != nil {
		return err
	}
	if command == "dev" {
		if err := checkDev(root, args); err != nil {
			return err
		}
	}
	// In development, `server` and `worker` run under live reload instead.
	if reload, hint := reloadSteps(root, command, args); reload != nil {
		steps = reload
	} else if hint != "" {
		_, _ = fmt.Fprintln(out, hint)
	}

	// server and worker run until they are stopped, under `go run` or Air, so
	// a stop signal has to reach the app itself and not just its parent.
	run := (*exec.Cmd).Run
	if command == "server" || command == "worker" || command == "dev" {
		run = runStoppable
	}

	for _, argv := range steps {
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Dir = root
		cmd.Stdin = os.Stdin
		cmd.Stdout = out
		cmd.Stderr = os.Stderr
		if argv[0] == "go" && len(argv) > 1 && argv[1] == "run" {
			cmd.Stderr = goRunStderr{os.Stderr}
		}
		err := run(cmd)
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return &ExitError{Code: exit.ExitCode()}
		}
		if err != nil {
			return fmt.Errorf("%s: %w", command, err)
		}
	}
	return nil
}

// Tasks are spelled with colons (db:migrate, credentials:edit) and commands
// with spaces (server, generate, new), so nothing has to be translated. The app's own binary stays a plain Go CLI with spaces
// (`blog db prepare`), and that form is accepted here too.
//
// Tasks that destroy pass --yes on the developer's behalf: this tool runs on
// a laptop. The binary that runs in
// a container keeps asking, because there a mistake is not undoable.
var tasks = map[string][][]string{
	"db:create":         {{"go", "run", ".", "db", "create"}},
	"db:drop":           {{"go", "run", ".", "db", "drop", "--yes"}},
	"db:prepare":        {{"go", "run", ".", "db", "prepare"}},
	"db:setup":          {{"go", "run", ".", "db", "prepare"}},
	"db:reset":          {{"go", "run", ".", "db", "drop", "--yes"}, {"go", "run", ".", "db", "prepare"}},
	"db:migrate":        {{"go", "run", ".", "migrate", "up"}},
	"db:migrate:status": {{"go", "run", ".", "migrate", "status"}},
	"db:migrate:redo":   {{"go", "run", ".", "migrate", "down", "--yes"}, {"go", "run", ".", "migrate", "up"}},
	"db:rollback":       {{"go", "run", ".", "migrate", "down", "--yes"}},
	"db:version":        {{"go", "run", ".", "migrate", "version"}},
	"db:seed":           {{"go", "run", ".", "db", "seed"}},
	"credentials:edit":  {{"go", "tool", "credentials", "edit"}},
	"credentials:show":  {{"go", "tool", "credentials", "show"}},
	"credentials:get":   {{"go", "tool", "credentials", "get"}},
}

// plan maps a bogie command to what runs in the app, one or more steps that
// run in order and stop at the first failure. Extra args pass through to the
// last step, so `bogie test ./config/...`, `bogie server --help` and
// `bogie credentials:edit -e production` do what they say.
func plan(command string, args []string) ([][]string, error) {
	if steps, ok := tasks[command]; ok {
		return withArgs(steps, args), nil
	}

	var argv []string
	switch command {
	case "server":
		argv = []string{"go", "run", ".", "serve"}
	case "worker":
		argv = []string{"go", "run", ".", "worker"}
	case "dev":
		argv = devArgv(args)
		args = nil
	case "test":
		argv = []string{"go", "test", "-p", "1", "-race", "-cover"}
		if len(args) == 0 {
			args = []string{"./..."}
		}
	case "lint":
		argv = []string{"make", "lint"}
	case "ci":
		argv = []string{"bin/ci"}
	case "db", "migrate", "routes":
		// The app's own subcommands, exactly as the Makefile calls them.
		argv = []string{"go", "run", ".", command}
	case "credentials":
		// The pinned credentials tool, from the app's own go.mod.
		argv = []string{"go", "tool", "credentials"}
	default:
		// A colon task in a family Bogie spells itself (db:, credentials:)
		// that is not one of them is a typo, and the nearest is named. Any
		// other colon task is one of the app binary's own subcommands spelled
		// with a colon: api_keys:create is `blog api_keys create`, and the
		// binary says so if it has no such command.
		if strings.Contains(command, ":") && !knownFamily(command) {
			argv = append([]string{"go", "run", "."}, strings.Split(command, ":")...)
			break
		}
		return nil, unknown(command)
	}
	return [][]string{append(argv, args...)}, nil
}

// withArgs copies steps and appends args to the last one.
func withArgs(steps [][]string, args []string) [][]string {
	out := make([][]string, len(steps))
	for i, s := range steps {
		out[i] = append([]string(nil), s...)
	}
	last := len(out) - 1
	out[last] = append(out[last], args...)
	return out
}

// unknown names the nearest task when someone types one Bogie does not
// have, so `bogie db:migrate:up` points at db:migrate rather than at nothing.
// knownFamily reports whether a colon task starts like one Bogie spells
// itself, db: or credentials:.
func knownFamily(command string) bool {
	prefix := command[:strings.Index(command, ":")+1]
	for _, name := range taskNames() {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// taskNames is every colon task Bogie spells itself: the ones it proxies
// into the app, and the ones it runs (db:status). A typo should be able to
// name either.
func taskNames() []string {
	names := make([]string, 0, len(tasks)+len(toolTasks))
	for name := range tasks {
		names = append(names, name)
	}
	return append(names, toolTasks...)
}

func unknown(command string) error {
	prefix := command
	if i := strings.Index(command, ":"); i > 0 {
		prefix = command[:i+1]
	}
	var near []string
	for _, name := range taskNames() {
		if strings.HasPrefix(name, prefix) {
			near = append(near, name)
		}
	}
	if len(near) == 0 {
		return fmt.Errorf("%s: not a command the app provides", command)
	}
	return fmt.Errorf("%s: not a command; Bogie has %s", command, strings.Join(sorted(near), ", "))
}

func sorted(s []string) []string {
	out := append([]string(nil), s...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// appRoot walks up from dir to the directory holding bogie.toml, the way
// git finds .git, so a command works from any
// subdirectory of the app.
func appRoot(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, Marker)); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("not inside a bogie app: no %s in this directory or any parent (run `bogie new NAME` first)", Marker)
		}
		dir = parent
	}
}

// airConfig is the live reload configuration `bogie new` writes. Its presence
// is what turns reload on: delete it and `bogie server` is a plain
// `go run . serve` again, which is the escape hatch when a reload misbehaves.
const airConfig = ".air.toml"

// airModule is the reload tool, pinned in the app's own go.mod. An app
// generated before reload existed has the config file only after
// `bogie app:update`, and the module only after `go mod tidy`, so both are
// checked and a missing one explains itself rather than failing in `go tool`.
const airModule = "github.com/air-verse/air"

// reloadSteps returns the live-reload form of `server` and `worker`, or nil
// when reload does not apply and the plain `go run` should stand. The second
// result is a line to print first when reload was wanted but unavailable.
//
// Reload is development-only: production runs the compiled
// binary, and a container never rebuilds itself. It is also skipped when args
// were given, because those are one-off questions (`bogie server --help`)
// rather than the long-running loop reload exists for.
func reloadSteps(root, command string, args []string) ([][]string, string) {
	if command != "server" && command != "worker" {
		return nil, ""
	}
	if len(args) > 0 {
		return nil, ""
	}
	settings, err := readSettings(root)
	if err != nil {
		return nil, ""
	}
	// The app resolves <PREFIX>_ENV itself and defaults to development; the
	// tool reads the same variable so the two can never disagree about which
	// environment this is.
	if env := os.Getenv(scaffold.EnvPrefix(settings.Name) + "_ENV"); env != "" && env != "development" {
		return nil, ""
	}
	if _, err := os.Stat(filepath.Join(root, airConfig)); err != nil {
		return nil, ""
	}
	if !hasModule(root, airModule) {
		return nil, fmt.Sprintf("%s is present but %s is not in go.mod; running without reload (add it with: go get -tool %s)", airConfig, airModule, airModule)
	}

	argv := []string{"go", "tool", "air", "-c", airConfig}
	if command == "worker" {
		// One config for both roles. The worker overrides only what must
		// differ: its own binary, so the two builds cannot race on one path,
		// its own command, and its own error log.
		bin := "./tmp/" + settings.Name + "-worker"
		argv = append(argv,
			"--build.cmd", "go build -o "+bin+" .",
			"--build.full_bin", bin+" worker",
			"--build.log", "worker-build-errors.log",
		)
	}
	return [][]string{argv}, ""
}

// hasTool reports whether the app's go.mod pins a module under its tool
// directive, which is what `go tool` resolves; a require line alone is not.
func hasTool(root, module string) bool {
	b, err := os.ReadFile(filepath.Join(root, "go.mod"))
	return err == nil && slices.Contains(toolDirectives(b), module)
}

// hasModule reports whether the app's go.mod mentions a module path.
func hasModule(root, module string) bool {
	b, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return false
	}
	return strings.Contains(string(b), module)
}

// goRunStderr passes a child's stderr through, minus the line `go run` adds
// itself when the program exits non-zero ("exit status 1"). The app already
// said what went wrong, and Proxy returns its status to main, so the line only
// repeats it. go run writes it as one write of its own, so only a write that is
// exactly that line is dropped.
type goRunStderr struct{ w io.Writer }

var goRunExit = regexp.MustCompile(`^exit status \d+\n$`)

func (g goRunStderr) Write(p []byte) (int, error) {
	if goRunExit.Match(p) {
		return len(p), nil
	}
	return g.w.Write(p)
}

// procfile is what `bogie dev` runs, and goremanModule the tool that runs it,
// pinned in the app's own go.mod beside Air. Both are development-only: the
// image carries neither, and nothing imports goreman.
const (
	procfile      = "Procfile.dev"
	goremanModule = "github.com/mattn/goreman"
)

// goremanValueFlags are goreman's flags that take a value in the next word.
var goremanValueFlags = []string{"f", "p", "b", "basedir", "env"}

// devArgv is `go tool goreman` for `bogie dev`. goreman wants its flags
// before the subcommand and process names after it (goreman -f FILE start
// web), so the arguments are sorted into those two: a word starting with a
// dash is a flag, and takes the next word as its value when goreman's own
// flags of that name do (-f, -p, -b, -basedir, -env). Everything else names a
// process to start, so `bogie dev web` starts only web.
//
// The defaults come first, so a flag given again wins: -f Procfile.dev, and
// -rpc-server=false. goreman otherwise opens a control port on 0.0.0.0:8555 that
// anyone on the network can send start and stop commands to, and two apps
// started side by side would fight over it. `bogie dev -rpc-server=true` turns
// it back on.
func devArgv(args []string) []string {
	argv := []string{"go", "tool", "goreman", "-f", procfile, "-rpc-server=false"}
	var names []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			names = append(names, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			names = append(names, a)
			continue
		}
		argv = append(argv, a)
		name := strings.TrimLeft(a, "-")
		if !strings.Contains(name, "=") && i+1 < len(args) && slices.Contains(goremanValueFlags, name) {
			i++
			argv = append(argv, args[i])
		}
	}
	argv = append(argv, "start")
	return append(argv, names...)
}

// checkDev says what is missing, in terms of what to run, before goreman
// fails with something less helpful: an app made before bin/dev has no
// Procfile.dev and may not have the tool. A one-off question (--help) and a
// Procfile named with -f are left alone.
func checkDev(root string, args []string) error {
	named := false
	for _, a := range args {
		switch strings.TrimLeft(a, "-") {
		case "h", "help":
			return nil
		}
		if a == "-f" || a == "--f" || strings.HasPrefix(a, "-f=") || strings.HasPrefix(a, "--f=") {
			named = true
		}
	}
	if !named {
		if _, err := os.Stat(filepath.Join(root, procfile)); err != nil {
			return fmt.Errorf("dev: this app has no %s; run bogie app:update (it adds %s and bin/dev), or name one with -f", procfile, procfile)
		}
	}
	if !hasTool(root, goremanModule) {
		return fmt.Errorf("dev: %s is not in go.mod; run bogie app:update, or add it with: go get -tool %s", goremanModule, goremanModule)
	}
	return nil
}
