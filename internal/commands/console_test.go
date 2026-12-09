package commands

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	k, err := symbolsKey(root, "blog")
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

	edit(t, root, "app/boot.go", "package app\n")
	err = Console(nil, &out)
	if err == nil || !strings.Contains(err.Error(), "go get -tool") {
		t.Errorf("no yaegi: err = %v, want the command that adds it", err)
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
		out, err := renderDev(name, settings)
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
