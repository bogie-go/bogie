package recipes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseProfilerManifest(t *testing.T) {
	src := `
schema: 1
name: profiler
description: Development SQL profiler
bogie: ">=1.3.0"
packages:
  - github.com/bogie-go/profiler@v0.1.0
files:
  - src: recipe/profiler.go.tmpl
    dest: app/controllers/profiler.go
inserts:
  - file: app/application.go
    slot: bogie:boot
    imports:
      - github.com/bogie-go/profiler
    code: |
      var prof *profiler.Profiler
notes: |
  Visit /__profiler
`
	m, err := ParseManifestBytes([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if m.Name != "profiler" || m.Bogie != ">=1.3.0" {
		t.Fatalf("got %+v", m)
	}
	if len(m.Packages) != 1 || PackageModule(m.Packages[0]) != "github.com/bogie-go/profiler" {
		t.Fatalf("packages: %v", m.Packages)
	}
	if SlotMarker(m.Inserts[0].Slot) != "bogie:boot" {
		t.Fatalf("slot %q", m.Inserts[0].Slot)
	}
}

func TestParseRealProfilerManifest(t *testing.T) {
	dir := os.Getenv("BOGIE_PROFILER_RECIPE")
	if dir == "" {
		dir = "/tmp/profiler-recipe"
	}
	if _, err := os.Stat(filepath.Join(dir, "bogie-recipe.yaml")); err != nil {
		t.Skip("profiler recipe checkout not present")
	}
	m, err := ParseManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.Name != "profiler" {
		t.Fatalf("name %q", m.Name)
	}
	if len(m.Inserts) < 4 {
		t.Fatalf("inserts: %d", len(m.Inserts))
	}
}

func TestParseManifestRejectsHooksAndBadSchema(t *testing.T) {
	if _, err := ParseManifestBytes([]byte("schema: 2\nname: x\n")); err == nil {
		t.Fatal("schema 2 should fail")
	}
	if _, err := ParseManifestBytes([]byte("schema: 1\nname: profiler\nhooks:\n  install: echo hi\n")); err == nil {
		t.Fatal("hooks should fail")
	}
	if _, err := ParseManifestBytes([]byte("schema: 1\nname: Bad Name\n")); err == nil {
		t.Fatal("bad name should fail")
	}
}

func TestParseManifestPatches(t *testing.T) {
	src := `
schema: 1
name: stripe
patches:
  - file: config/config.go
    src: recipe/patches/config.go.patch
  - file: .env.example
    src: recipe/patches/env.example.patch
`
	m, err := ParseManifestBytes([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Patches) != 2 || m.Patches[0].File != "config/config.go" {
		t.Fatalf("patches: %+v", m.Patches)
	}
	if _, err := ParseManifestBytes([]byte("schema: 1\nname: stripe\npatches:\n  - file: ../secret\n    src: recipe/p.patch\n")); err == nil {
		t.Fatal("escaping patch file should fail")
	}
}

func TestParseVarsAndMigrations(t *testing.T) {
	src := `
schema: 1
name: demo
vars:
  path: /x
  title:
    default: Hello
    required: true
migrations:
  - recipe/db/migrate/one.sql
  - src: recipe/db/migrate/two.sql
    dest: db/migrate/two.sql
`
	m, err := ParseManifestBytes([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Vars) != 2 {
		t.Fatalf("vars: %+v", m.Vars)
	}
	if len(m.Migrations) != 2 || m.Migrations[1].Dest != "db/migrate/two.sql" {
		t.Fatalf("migrations: %+v", m.Migrations)
	}
}

func TestSafeRelRejectsEscape(t *testing.T) {
	if err := safeRel("../etc/passwd"); err == nil {
		t.Fatal("expected error")
	}
	if err := safeRel("/abs"); err == nil {
		t.Fatal("expected error")
	}
}

func TestConstraint(t *testing.T) {
	if err := CheckBogie(">=1.3.0", "dev+abc"); err != nil {
		t.Fatal(err)
	}
	if err := CheckBogie(">=1.3.0", "v1.2.2-0.20261221122603-a790d430d923"); err != nil {
		t.Fatal(err)
	}
	if err := CheckBogie(">=1.3.0", "v1.3.0"); err != nil {
		t.Fatal(err)
	}
	if err := CheckBogie(">=1.3.0", "v1.2.1"); err == nil {
		t.Fatal("1.2.1 should fail >=1.3.0")
	}
	if err := CheckBogie(">=1.2.0 <2.0.0", "v1.3.0"); err != nil {
		t.Fatal(err)
	}
}

func TestParseSpec(t *testing.T) {
	s, err := ParseSpec("profiler@v0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if s.Source != "profiler" || s.Ref != "v0.1.0" {
		t.Fatalf("%+v", s)
	}
	s, err = ParseSpec("./local/profiler")
	if err != nil {
		t.Fatal(err)
	}
	if s.Source != "./local/profiler" || s.Ref != "" {
		t.Fatalf("%+v", s)
	}
}

func TestInsertAndRemoveFence(t *testing.T) {
	src := []byte("package app\n\nfunc f() {\n\tvar bootOpts []BootOption\n\t// bogie:boot\n\tcore, err := Boot()\n}\n")
	out, changed, err := InsertFence(src, "app/application.go", "profiler", "bogie:boot", "var prof *profiler.Profiler\n")
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected insert")
	}
	got := string(out)
	if !strings.Contains(got, "// bogie:recipe:profiler:start") || !strings.Contains(got, "var prof *profiler.Profiler") {
		t.Fatalf("fence missing:\n%s", got)
	}
	if !strings.Contains(got, "// bogie:boot") {
		t.Fatal("slot was removed")
	}
	again, changed, err := InsertFence(out, "app/application.go", "profiler", "boot", "var prof *profiler.Profiler\n")
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("second insert should be idempotent")
	}
	_ = again
	stripped, changed := RemoveFences(out, "profiler")
	if !changed {
		t.Fatal("expected remove")
	}
	if strings.Contains(string(stripped), "bogie:recipe:profiler") {
		t.Fatalf("fence still there:\n%s", stripped)
	}
	if !strings.Contains(string(stripped), "// bogie:boot") {
		t.Fatal("slot gone after remove")
	}
}

func TestInsertMissingMarker(t *testing.T) {
	_, _, err := InsertFence([]byte("package app\n"), "app/application.go", "profiler", "boot", "x")
	if err == nil || !strings.Contains(err.Error(), "bogie:boot") {
		t.Fatalf("err = %v", err)
	}
}
