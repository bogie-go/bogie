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

func TestRemoveKeepsEditedFileAfterUpdate(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a generated app")
	}
	app, recipe, opts := setupHelloApp(t)
	if err := Add(recipe, opts); err != nil {
		t.Fatalf("add: %v\n%s", err, opts.Out)
	}
	path := filepath.Join(app, "app/controllers/hello.go")
	edited := read(t, app, "app/controllers/hello.go") + "\n// mine\n"
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	resetOut(opts)
	if err := Update(recipe, opts); err != nil {
		t.Fatalf("update: %v\n%s", err, opts.Out)
	}
	if !strings.Contains(read(t, app, "app/controllers/hello.go"), "// mine") {
		t.Fatal("update dropped the user edit")
	}
	resetOut(opts)
	err := Remove("hello", opts)
	if err == nil {
		t.Fatal("remove should not finish while an edited file remains")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("edited hello.go should still be there")
	}
	if !strings.Contains(read(t, app, "app/controllers/hello.go"), "// mine") {
		t.Fatal("remove deleted or rewrote the edited file")
	}
}

func TestRemoveKeepsReplaceUntilForce(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a generated app")
	}
	app, recipe, opts := setupHelloApp(t)
	if err := Add(recipe, opts); err != nil {
		t.Fatalf("add: %v\n%s", err, opts.Out)
	}
	path := filepath.Join(app, "app/controllers/hello.go")
	if err := os.WriteFile(path, []byte(read(t, app, "app/controllers/hello.go")+"\n// mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resetOut(opts)
	if err := Remove("hello", opts); err == nil {
		t.Fatal("remove without --force should stop while the edited file remains")
	}
	mod := read(t, app, "go.mod")
	if !strings.Contains(mod, "replace example.com/hello") {
		t.Fatalf("kept file still needs the local replace:\n%s", mod)
	}
	build := exec.Command("go", "build", "./...")
	build.Dir = app
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("app should still build with the kept file:\n%s", out)
	}
	opts.Force = true
	resetOut(opts)
	if err := Remove("hello", opts); err != nil {
		t.Fatalf("remove --force: %v\n%s", err, opts.Out)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("remove --force should delete the edited file")
	}
	if strings.Contains(read(t, app, "go.mod"), "example.com/hello") {
		t.Fatalf("go.mod still names the recipe:\n%s", read(t, app, "go.mod"))
	}
}

func TestAddConflictLeavesGoModUntouched(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a generated app")
	}
	app, recipe, opts := setupHelloApp(t)
	before := read(t, app, "go.mod")
	if err := os.WriteFile(filepath.Join(app, "app/controllers/hello.go"), []byte("package controllers\n\n// already here\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Add(recipe, opts); err == nil {
		t.Fatal("add should refuse a conflicting dest")
	}
	if read(t, app, "go.mod") != before {
		t.Fatalf("go.mod changed on conflict:\nbefore:\n%s\nafter:\n%s", before, read(t, app, "go.mod"))
	}
	if _, err := os.Stat(filepath.Join(app, StateFile)); !os.IsNotExist(err) {
		t.Fatal("conflict wrote bogie.recipes.yaml")
	}
}

func TestInsertCodeRendersTemplate(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a generated app")
	}
	app, recipe, opts := setupHelloApp(t)
	yaml := read(t, recipe, "bogie-recipe.yaml")
	yaml = strings.Replace(yaml, "_ = hello.Message()", "_ = hello.Message(); _ = \"{{.Module}}\"", 1)
	if err := os.WriteFile(filepath.Join(recipe, "bogie-recipe.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Add(recipe, opts); err != nil {
		t.Fatalf("add: %v\n%s", err, opts.Out)
	}
	got := read(t, app, "app/application.go")
	if strings.Contains(got, "{{.Module}}") {
		t.Fatalf("insert left the template action unrendered:\n%s", got)
	}
	if !strings.Contains(got, "example.com/blog") {
		t.Fatalf("insert did not render .Module:\n%s", got)
	}
}

func TestUpdateConflictReturnsError(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a generated app")
	}
	app, recipe, opts := setupHelloApp(t)
	gitRecipe(t, recipe)
	if err := Add(recipe, opts); err != nil {
		t.Fatalf("add: %v\n%s", err, opts.Out)
	}
	path := filepath.Join(app, "app/controllers/hello.go")
	body := strings.Replace(read(t, app, "app/controllers/hello.go"), "recipe's greeting", "user greeting", 1)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	tmpl := filepath.Join(recipe, "recipe/hello.go.tmpl")
	updated := strings.Replace(read(t, recipe, "recipe/hello.go.tmpl"), "recipe's greeting", "recipe greeting", 1)
	if err := os.WriteFile(tmpl, []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRecipe(t, recipe)
	resetOut(opts)
	if err := Update(recipe, opts); err == nil {
		t.Fatal("update should fail when the merge leaves conflict markers")
	}
	if !strings.Contains(read(t, app, "app/controllers/hello.go"), "<<<<<<<") {
		t.Fatalf("expected conflict markers:\n%s", read(t, app, "app/controllers/hello.go"))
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

func gitRecipe(t *testing.T, dir string) {
	t.Helper()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); os.IsNotExist(err) {
		run("init", "-q")
		run("config", "user.email", "ci@example.com")
		run("config", "user.name", "ci")
	}
	run("add", "-A")
	run("commit", "-qm", "recipe")
}

func setupHelloApp(t *testing.T) (app, recipe string, opts Options) {
	t.Helper()
	root := t.TempDir()
	app = filepath.Join(root, "blog")
	recipe = writeHelloRecipe(t, root)
	bogie := buildBogie(t)
	cmd := exec.Command(bogie, "new", "blog", "--module=example.com/blog")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("new: %v\n%s", err, out)
	}
	var buf bytes.Buffer
	opts = Options{
		Root: app, Out: &buf, Bogie: "dev",
		App: scaffold.Vars{Name: "blog", Module: "example.com/blog", EnvPrefix: "BLOG", DBName: "blog"},
	}
	return app, recipe, opts
}

func resetOut(opts Options) {
	if buf, ok := opts.Out.(*bytes.Buffer); ok {
		buf.Reset()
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
