package commands

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/bogie-go/bogie/templates"
)

// devDir is where `bogie runner` and `bogie console` keep what they generate
// inside an app. It is gitignored and kept out of the image, and Go's ./...
// skips it, so none of it is built, linted or tested with the app.
const devDir = ".bogie"

// bootFile is the shared start-up both of them call (app.Boot). An app made
// before it existed has to take it from `bogie app:update` first.
const bootFile = "app/boot.go"

// devApp finds the app the way every command does and checks it has what the
// development tools build on.
func devApp(command string) (root string, settings Settings, err error) {
	root, err = appRoot(".")
	if err != nil {
		return "", Settings{}, err
	}
	settings, err = readSettings(root)
	if err != nil {
		return "", Settings{}, err
	}
	boot, err := os.ReadFile(filepath.Join(root, bootFile))
	if err != nil {
		return "", Settings{}, fmt.Errorf("%s: this app has no %s, the start-up the server, runner and console share; run bogie app:update first", command, bootFile)
	}
	// The host the console builds calls app.WithLogger; an app.Boot from the
	// first console release has no options.
	if command == "console" && !strings.Contains(string(boot), "func WithLogger(") {
		return "", Settings{}, fmt.Errorf("console: %s predates the console's quiet start-up (no WithLogger); run bogie app:update first", bootFile)
	}
	if hasConflictMarkers(boot) {
		return "", Settings{}, fmt.Errorf("%s: %s has conflict markers; resolve them first (bogie app:update left them)", command, bootFile)
	}
	// What the host imports: the layers v0.5.0 introduced.
	for _, dir := range []string{"app/models", "db/adapter", "db/sqlc"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(dir))); err != nil {
			return "", Settings{}, fmt.Errorf("%s: this app has no %s; it predates the v0.5.0 layout, see bogie app:update", command, dir)
		}
	}
	return root, settings, nil
}

// renderDev renders one of the templates in templates.Dev.
func renderDev(name string, data any) ([]byte, error) {
	src, err := templates.Dev.ReadFile("dev/" + name)
	if err != nil {
		return nil, err
	}
	t, err := template.New(name).Parse(string(src))
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", name, err)
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("render %s: %w", name, err)
	}
	return buf.Bytes(), nil
}

// writeIfChanged writes content unless the file already holds it, so the
// build cache sees an untouched file as untouched.
func writeIfChanged(path string, content []byte) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, content) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, content, 0o644)
}

// runChild runs argv in dir with the terminal attached and returns its exit
// status as an ExitError. Ctrl-C reaches the child on its own, as part of the
// terminal's process group; this process ignores it so it is still here to
// clean up afterwards. viaGoRun says argv is a `go run`, whose stderr gets the
// "exit status" line filtered out.
func runChild(dir string, argv []string, name string, viaGoRun bool) error {
	// go run adds an "exit status N" line of its own, which the filter drops.
	// The console host is not go run, so it keeps the real stderr (below).
	var stderr io.Writer = goRunStderr{os.Stderr}
	if !viaGoRun {
		// Handed over as the terminal itself, not through a pipe and a copying
		// goroutine: an error written to stderr and the next prompt written to
		// stdout then reach the screen in the order the program wrote them.
		stderr = os.Stderr
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Stdin, cmd.Stdout = os.Stdin, os.Stdout
	cmd.Stderr = stderr

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt)
	defer signal.Stop(sigs)

	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return &ExitError{Code: exit.ExitCode()}
	}
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// goVersion is `go version` as the app sees it, which is what the symbols
// the console extracts depend on.
func goVersion(root string) string {
	cmd := exec.Command("go", "version")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}
