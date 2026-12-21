package recipes

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bogie-go/bogie/internal/scaffold"
)

func TestAddRemoveLocalRecipe(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a generated app")
	}
	root := t.TempDir()
	app := filepath.Join(root, "blog")
	recipe := writeHelloRecipe(t, root)

	bogie := buildBogie(t)
	cmd := exec.Command(bogie, "new", "blog", "--module=example.com/blog")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("new: %v\n%s", err, out)
	}

	var buf bytes.Buffer
	opts := Options{
		Root:  app,
		Out:   &buf,
		Bogie: "dev",
		App: scaffold.Vars{
			Name: "blog", Module: "example.com/blog", EnvPrefix: "BLOG", DBName: "blog",
		},
	}
	if err := Add(recipe, opts); err != nil {
		t.Fatalf("add: %v\n%s", err, buf.String())
	}
	if _, err := os.Stat(filepath.Join(app, "app/controllers/hello.go")); err != nil {
		t.Fatal(err)
	}
	appGo := read(t, app, "app/application.go")
	if !strings.Contains(appGo, "bogie:recipe:hello:start") {
		t.Fatalf("boot fence missing:\n%s", appGo)
	}
	if !strings.Contains(read(t, app, "go.mod"), "example.com/hello") {
		t.Fatalf("go.mod missing the recipe module:\n%s", read(t, app, "go.mod"))
	}
	if !strings.Contains(read(t, app, "go.mod"), "replace example.com/hello") {
		t.Fatalf("local recipe should replace the module:\n%s", read(t, app, "go.mod"))
	}
	state := read(t, app, StateFile)
	if !strings.Contains(state, "name: hello") {
		t.Fatalf("state:\n%s", state)
	}

	build := exec.Command("go", "build", "./...")
	build.Dir = app
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build after add: %v\n%s", err, out)
	}

	buf.Reset()
	if err := Remove("hello", opts); err != nil {
		t.Fatalf("remove: %v\n%s", err, buf.String())
	}
	if _, err := os.Stat(filepath.Join(app, "app/controllers/hello.go")); !os.IsNotExist(err) {
		t.Fatal("hello.go should be gone")
	}
	if strings.Contains(read(t, app, "app/application.go"), "bogie:recipe:hello") {
		t.Fatal("fence still in application.go")
	}
	if strings.Contains(read(t, app, "go.mod"), "example.com/hello") {
		t.Fatalf("go.mod still has the recipe:\n%s", read(t, app, "go.mod"))
	}
	build = exec.Command("go", "build", "./...")
	build.Dir = app
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build after remove: %v\n%s", err, out)
	}
}

func TestUpdateLocalRecipe(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a generated app")
	}
	root := t.TempDir()
	app := filepath.Join(root, "blog")
	recipe := writeHelloRecipe(t, root)
	bogie := buildBogie(t)
	cmd := exec.Command(bogie, "new", "blog", "--module=example.com/blog")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("new: %v\n%s", err, out)
	}
	var buf bytes.Buffer
	opts := Options{
		Root: app, Out: &buf, Bogie: "dev",
		App: scaffold.Vars{Name: "blog", Module: "example.com/blog", EnvPrefix: "BLOG", DBName: "blog"},
	}
	if err := Add(recipe, opts); err != nil {
		t.Fatalf("add: %v\n%s", err, buf.String())
	}
	tmpl := filepath.Join(recipe, "recipe/hello.go.tmpl")
	body := read(t, recipe, "recipe/hello.go.tmpl")
	body = strings.Replace(body, "recipe's greeting", "recipe's updated greeting", 1)
	if err := os.WriteFile(tmpl, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if err := Update(recipe, opts); err != nil {
		t.Fatalf("update: %v\n%s", err, buf.String())
	}
	if !strings.Contains(read(t, app, "app/controllers/hello.go"), "updated greeting") {
		t.Fatalf("update did not rewrite hello.go:\n%s", read(t, app, "app/controllers/hello.go"))
	}
}

func TestAddPretendWritesNothing(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a generated app")
	}
	root := t.TempDir()
	app := filepath.Join(root, "blog")
	recipe := writeHelloRecipe(t, root)
	bogie := buildBogie(t)
	cmd := exec.Command(bogie, "new", "blog", "--module=example.com/blog")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("new: %v\n%s", err, out)
	}
	var buf bytes.Buffer
	opts := Options{Root: app, Out: &buf, Pretend: true, Bogie: "dev", App: scaffold.Vars{Name: "blog", Module: "example.com/blog"}}
	if err := Add(recipe, opts); err != nil {
		t.Fatalf("pretend: %v\n%s", err, buf.String())
	}
	if _, err := os.Stat(filepath.Join(app, StateFile)); !os.IsNotExist(err) {
		t.Fatal("pretend wrote bogie.recipes.yaml")
	}
	if _, err := os.Stat(filepath.Join(app, "app/controllers/hello.go")); !os.IsNotExist(err) {
		t.Fatal("pretend wrote hello.go")
	}
}

func writeHelloRecipe(t *testing.T, root string) string {
	t.Helper()
	dir := filepath.Join(root, "hello")
	if err := os.MkdirAll(filepath.Join(dir, "recipe"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/hello\n\ngo 1.25.0\n")
	write("hello.go", "package hello\n\nfunc Message() string { return \"hello\" }\n")
	write("recipe/hello.go.tmpl", "package controllers\n\nimport \"example.com/hello\"\n\n// HelloMessage is the recipe's greeting, wired so the app imports the module.\nfunc HelloMessage() string { return hello.Message() }\n")
	write("bogie-recipe.yaml", `schema: 1
name: hello
description: a tiny recipe for tests
bogie: ">=1.0.0"
packages:
  - example.com/hello@v0.0.0
files:
  - src: recipe/hello.go.tmpl
    dest: app/controllers/hello.go
inserts:
  - file: app/application.go
    slot: bogie:boot
    imports:
      - example.com/hello
    code: |
      _ = hello.Message()
`)
	return dir
}

func buildBogie(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bogie")
	cmd := exec.Command("go", "build", "-o", bin, "github.com/bogie-go/bogie")
	cmd.Dir = moduleRoot(t)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build bogie: %v\n%s", err, out)
	}
	return bin
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(wd, "go.mod")); err == nil {
			if _, err := os.Stat(filepath.Join(wd, "internal", "recipes")); err == nil {
				return wd
			}
		}
		parent := filepath.Dir(wd)
		if parent == wd {
			t.Fatal("module root not found")
		}
		wd = parent
	}
}

func read(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
