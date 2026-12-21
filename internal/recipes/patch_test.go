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

func TestEcommerceRecipeCleanInstall(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a generated app")
	}
	app, recipe, opts, buf := setupEcommerceApp(t, false)
	if err := Add(recipe, opts); err != nil {
		t.Fatalf("add: %v\n%s", err, buf.String())
	}
	cfg := read(t, app, "config/config.go")
	if !strings.Contains(cfg, "StripeSecretKey") {
		t.Fatalf("config.go missing StripeSecretKey:\n%s", cfg)
	}
	if strings.Contains(cfg, "<<<<<<<") {
		t.Fatalf("clean install left conflict markers:\n%s", cfg)
	}
	if !strings.Contains(cfg, "example.com/blog") {
		t.Fatalf("patch template did not render .Module:\n%s", cfg)
	}
	env := read(t, app, ".env.example")
	if !strings.Contains(env, "STRIPE_SECRET_KEY") {
		t.Fatalf(".env.example missing STRIPE_SECRET_KEY:\n%s", env)
	}
	if !strings.Contains(read(t, app, "app/application.go"), "bogie:recipe:stripe:start") {
		t.Fatal("wire fence missing")
	}
	if !strings.Contains(read(t, app, "app/controllers/routes.go"), "bogie:recipe:stripe:start") {
		t.Fatal("routes fence missing")
	}
	state := read(t, app, StateFile)
	if !strings.Contains(state, "file: config/config.go") || !strings.Contains(state, "patch_sha256:") {
		t.Fatalf("state missing patch record:\n%s", state)
	}

	build := exec.Command("go", "build", "./...")
	build.Dir = app
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build after add: %v\n%s", err, out)
	}
	test := exec.Command("go", "test", "./config/...")
	test.Dir = app
	if out, err := test.CombinedOutput(); err != nil {
		t.Fatalf("config tests after add: %v\n%s", err, out)
	}
}

func TestEcommerceRecipePretendWritesNothing(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a generated app")
	}
	app, recipe, opts, buf := setupEcommerceApp(t, false)
	opts.Pretend = true
	before := read(t, app, "config/config.go")
	if err := Add(recipe, opts); err != nil {
		t.Fatalf("pretend: %v\n%s", err, buf.String())
	}
	if read(t, app, "config/config.go") != before {
		t.Fatal("pretend patched config.go")
	}
	if _, err := os.Stat(filepath.Join(app, StateFile)); !os.IsNotExist(err) {
		t.Fatal("pretend wrote bogie.recipes.yaml")
	}
}

func TestEcommerceRecipeMergesUserConfigField(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a generated app")
	}
	app, recipe, opts, buf := setupEcommerceApp(t, false)
	cfgPath := filepath.Join(app, "config/config.go")
	cfg := read(t, app, "config/config.go")
	edited := strings.Replace(cfg, "\tKeyFile string `mapstructure:\"-\"`\n", "\tKeyFile string `mapstructure:\"-\"`\n\n\tSupportEmail string `mapstructure:\"support_email\"`\n", 1)
	if edited == cfg {
		t.Fatal("could not insert SupportEmail into config.go")
	}
	if err := os.WriteFile(cfgPath, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Add(recipe, opts); err != nil {
		t.Fatalf("add: %v\n%s", err, buf.String())
	}
	got := read(t, app, "config/config.go")
	if !strings.Contains(got, "SupportEmail") {
		t.Fatalf("user field lost:\n%s", got)
	}
	if !strings.Contains(got, "StripeSecretKey") {
		t.Fatalf("recipe field missing:\n%s", got)
	}
	if strings.Contains(got, "<<<<<<<") {
		t.Fatalf("unexpected conflict:\n%s", got)
	}
}

func TestEcommerceRecipeReportsOverlapConflict(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a generated app")
	}
	app, recipe, opts, buf := setupEcommerceApp(t, false)
	cfgPath := filepath.Join(app, "config/config.go")
	cfg := read(t, app, "config/config.go")
	edited := strings.Replace(cfg, "\t// bogie:config\n", "\tStripeSecretKey string `mapstructure:\"legacy_stripe_key\"`\n\t// bogie:config\n", 1)
	if edited == cfg {
		t.Fatal("could not edit the patch site")
	}
	if err := os.WriteFile(cfgPath, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	err := Add(recipe, opts)
	if err == nil {
		t.Fatalf("expected conflict, got success:\n%s", buf.String())
	}
	if !strings.Contains(buf.String(), "conflict") {
		t.Fatalf("conflict was not reported:\n%s", buf.String())
	}
	got := read(t, app, "config/config.go")
	if !strings.Contains(got, "<<<<<<<") {
		t.Fatalf("conflict markers missing; user edits may have been dropped:\n%s", got)
	}
	if !strings.Contains(got, "legacy_stripe_key") {
		t.Fatalf("user edit silently dropped:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(app, StateFile)); !os.IsNotExist(err) {
		t.Fatal("conflicted add recorded the recipe")
	}
}

func TestEcommerceRecipeUpdateAndRemove(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a generated app")
	}
	app, recipe, opts, buf := setupEcommerceApp(t, false)
	original := read(t, app, "config/config.go")
	originalEnv := read(t, app, ".env.example")
	if err := Add(recipe, opts); err != nil {
		t.Fatalf("add: %v\n%s", err, buf.String())
	}

	stock := original
	updated := strings.Replace(stock, "\t// bogie:config\n", "\tStripeSecretKey string `mapstructure:\"stripe_secret_key\"`\n\tStripeWebhookSecret string `mapstructure:\"stripe_webhook_secret\"`\n\t// bogie:config\n", 1)
	writePatch(t, recipe, "recipe/patches/config.go.patch", "config/config.go", stock, updated)

	buf.Reset()
	if err := Update(recipe, opts); err != nil {
		t.Fatalf("update: %v\n%s", err, buf.String())
	}
	got := read(t, app, "config/config.go")
	if !strings.Contains(got, "StripeWebhookSecret") {
		t.Fatalf("update did not re-merge the patch:\n%s", got)
	}

	buf.Reset()
	if err := Remove("stripe", opts); err != nil {
		t.Fatalf("remove: %v\n%s", err, buf.String())
	}
	got = read(t, app, "config/config.go")
	if strings.Contains(got, "StripeSecretKey") || strings.Contains(got, "StripeWebhookSecret") {
		t.Fatalf("remove left recipe fields:\n%s", got)
	}
	if strings.Contains(read(t, app, ".env.example"), "STRIPE_SECRET_KEY") {
		t.Fatalf("remove left STRIPE_SECRET_KEY:\n%s", read(t, app, ".env.example"))
	}
	if read(t, app, ".env.example") != originalEnv {
		t.Fatalf(".env.example not restored:\n%s", read(t, app, ".env.example"))
	}
}

func TestEcommerceRecipeRemoveWarnsWhenUserEditedPatch(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a generated app")
	}
	app, recipe, opts, buf := setupEcommerceApp(t, false)
	if err := Add(recipe, opts); err != nil {
		t.Fatalf("add: %v\n%s", err, buf.String())
	}
	cfgPath := filepath.Join(app, "config/config.go")
	cfg := read(t, app, "config/config.go")
	edited := strings.Replace(cfg, "StripeSecretKey string `mapstructure:\"stripe_secret_key\"`", "StripeSecretKey string `mapstructure:\"stripe_secret_key\"` // user note", 1)
	if edited == cfg {
		t.Fatal("could not edit patched line")
	}
	if err := os.WriteFile(cfgPath, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}

	buf.Reset()
	if err := Remove("stripe", opts); err != nil {
		t.Fatalf("remove: %v\n%s", err, buf.String())
	}
	if !strings.Contains(buf.String(), "left in place") {
		t.Fatalf("expected a keep warning:\n%s", buf.String())
	}
	got := read(t, app, "config/config.go")
	if !strings.Contains(got, "user note") || !strings.Contains(got, "StripeSecretKey") {
		t.Fatalf("remove overwrote the user's edit:\n%s", got)
	}
}

func TestEcommerceRecipeRemoveKeepsUnrelatedUserField(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a generated app")
	}
	app, recipe, opts, buf := setupEcommerceApp(t, false)
	if err := Add(recipe, opts); err != nil {
		t.Fatalf("add: %v\n%s", err, buf.String())
	}
	cfgPath := filepath.Join(app, "config/config.go")
	cfg := read(t, app, "config/config.go")
	edited := strings.Replace(cfg, "\tKeyFile string `mapstructure:\"-\"`\n", "\tKeyFile string `mapstructure:\"-\"`\n\n\tSupportEmail string `mapstructure:\"support_email\"`\n", 1)
	if err := os.WriteFile(cfgPath, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if err := Remove("stripe", opts); err != nil {
		t.Fatalf("remove: %v\n%s", err, buf.String())
	}
	got := read(t, app, "config/config.go")
	if strings.Contains(got, "StripeSecretKey") {
		t.Fatalf("recipe field still present:\n%s", got)
	}
	if !strings.Contains(got, "SupportEmail") {
		t.Fatalf("user field lost on remove:\n%s", got)
	}
}

func setupEcommerceApp(t *testing.T, jobs bool) (app, recipe string, opts Options, buf *bytes.Buffer) {
	t.Helper()
	root := t.TempDir()
	app = filepath.Join(root, "blog")
	bogie := buildBogie(t)
	args := []string{"new", "blog", "--module=example.com/blog"}
	if jobs {
		args = append(args, "--jobs")
	}
	cmd := exec.Command(bogie, args...)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("new: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(app, ".env.example"), []byte("# Local overrides. Copy to .env; never commit secrets.\nDATABASE_URL=\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	recipe = writeStripeRecipe(t, root, app)
	buf = &bytes.Buffer{}
	opts = Options{
		Root:  app,
		Out:   buf,
		Bogie: "dev",
		App: scaffold.Vars{
			Name: "blog", Module: "example.com/blog", EnvPrefix: "BLOG", DBName: "blog",
			IDScheme: "bigint", Jobs: jobs,
		},
	}
	return app, recipe, opts, buf
}

func writeStripeRecipe(t *testing.T, root, app string) string {
	t.Helper()
	dir := filepath.Join(root, "stripe")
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
	stock := read(t, app, "config/config.go")
	patched := strings.Replace(stock, "\t// bogie:config\n", "\t// StripeSecretKey is the {{.Module}} checkout secret.\n\tStripeSecretKey string `mapstructure:\"stripe_secret_key\"`\n\t// bogie:config\n", 1)
	if patched == stock {
		t.Fatal("stock config.go has no // bogie:config line to patch")
	}
	env := read(t, app, ".env.example")
	envPatched := env + "\n# Stripe ({{index .Var \"currency\"}})\nSTRIPE_SECRET_KEY=\n"

	write("recipe/checkout.go.tmpl", "package controllers\n\n// CheckoutReady reports that the stripe recipe is wired.\nfunc CheckoutReady() bool { return true }\n")
	write("recipe/patches/config.go.patch", unifiedDiff(t, "config/config.go", stock, patched))
	write("recipe/patches/env.example.patch", unifiedDiff(t, ".env.example", env, envPatched))
	write("bogie-recipe.yaml", `schema: 1
name: stripe
description: mini e-commerce checkout recipe
bogie: ">=1.0.0"
vars:
  currency:
    default: usd
files:
  - src: recipe/checkout.go.tmpl
    dest: app/controllers/checkout.go
inserts:
  - file: app/application.go
    slot: bogie:wire
    code: |
      _ = controllers.CheckoutReady()
  - file: app/controllers/routes.go
    slot: bogie:routes
    code: |
      _ = CheckoutReady()
patches:
  - file: config/config.go
    src: recipe/patches/config.go.patch
  - file: .env.example
    src: recipe/patches/env.example.patch
`)
	return dir
}

func writePatch(t *testing.T, recipe, rel, file, old, new string) {
	t.Helper()
	path := filepath.Join(recipe, rel)
	if err := os.WriteFile(path, []byte(unifiedDiff(t, file, old, new)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func unifiedDiff(t *testing.T, file, old, neu string) string {
	t.Helper()
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "old")
	newPath := filepath.Join(dir, "new")
	if err := os.WriteFile(oldPath, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newPath, []byte(neu), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("diff", "-u", "--label", "a/"+file, "--label", "b/"+file, oldPath, newPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 1 {
			t.Fatalf("diff: %v\n%s", err, out)
		}
	}
	return string(out)
}
