package commands

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/bogie-go/credentials/pkg/credentials"

	"github.com/bogie-go/bogie/internal/scaffold"
)

// The Next block is the first thing a new user reads after `bogie new`; it
// must list the steps a fresh machine needs before the server can start:
// Postgres up, then the database prepared.
func TestNewPrintsEveryStepToAServingApp(t *testing.T) {
	t.Chdir(t.TempDir())
	var out bytes.Buffer
	if err := New([]string{"blog", "--skip-tidy"}, &out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	_, next, ok := strings.Cut(got, "\nNext:\n")
	if !ok {
		t.Fatalf("no Next block in:\n%s", got)
	}
	want := []string{"cd blog", "make up", "bogie db:prepare", "bogie server", "curl localhost:8080/healthz"}
	at := 0
	for _, w := range want {
		i := strings.Index(next[at:], w)
		if i < 0 {
			t.Fatalf("Next block is missing %q (or has it out of order):\n%s", w, next)
		}
		at += i + len(w)
	}
}

// The root Server is server.go, matching a namespace package, so a new app
// does not have two files named application.go.
func TestNewWritesRootServerNotApplicationGo(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := New([]string{"blog", "--skip-tidy"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join("blog", "app", "controllers", "server.go")); err != nil {
		t.Errorf("bogie new did not write app/controllers/server.go: %v", err)
	}
	if _, err := os.Stat(filepath.Join("blog", "app", "controllers", "application.go")); err == nil {
		t.Error("bogie new still wrote app/controllers/application.go")
	}
	body, err := os.ReadFile(filepath.Join("blog", "app", "controllers", "server.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"type Server struct", "// bogie:controllers", "func NewServer(", "func (s *Server) Start("} {
		if !strings.Contains(string(body), want) {
			t.Errorf("server.go lacks %q", want)
		}
	}
}

var secretKeyBaseLine = regexp.MustCompile(`(?m)^secret_key_base: ([0-9a-f]{64})$`)

func developmentSecretKeyBase(t *testing.T, app string) string {
	t.Helper()
	ed := credentials.NewConfigEditor(filepath.Join(app, "config"), "credentials.yml.enc", "master.key", "")
	plain, err := ed.Show()
	if err != nil {
		t.Fatalf("decrypt %s credentials: %v", app, err)
	}
	m := secretKeyBaseLine.FindSubmatch(plain)
	if m == nil {
		t.Fatalf("%s credentials lack a 64-char hex secret_key_base:\n%s", app, plain)
	}
	if _, err := hex.DecodeString(string(m[1])); err != nil {
		t.Fatalf("%s secret_key_base is not hex: %v", app, err)
	}
	return string(m[1])
}

// bogie new seeds a random secret_key_base in the development credentials,
// unique per app, and never overwrites an existing key or credentials file.
func TestNewSeedsAUniqueSecretKeyBase(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := New([]string{"blog", "--skip-tidy"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if err := New([]string{"shop", "--skip-tidy"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	a := developmentSecretKeyBase(t, "blog")
	b := developmentSecretKeyBase(t, "shop")
	if a == b {
		t.Errorf("two apps share secret_key_base %s", a)
	}

	keyBefore, err := os.ReadFile(filepath.Join("blog", "config", "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	credsBefore, err := os.ReadFile(filepath.Join("blog", "config", "credentials.yml.enc"))
	if err != nil {
		t.Fatal(err)
	}
	if err := writeCredentials("blog", scaffold.Vars{Name: "blog", DBName: "blog"}, false, func(scaffold.Action) {}); err != nil {
		t.Fatal(err)
	}
	keyAfter, err := os.ReadFile(filepath.Join("blog", "config", "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	credsAfter, err := os.ReadFile(filepath.Join("blog", "config", "credentials.yml.enc"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(keyBefore, keyAfter) {
		t.Error("writeCredentials overwrote config/master.key")
	}
	if !bytes.Equal(credsBefore, credsAfter) {
		t.Error("writeCredentials overwrote config/credentials.yml.enc")
	}
	if got := developmentSecretKeyBase(t, "blog"); got != a {
		t.Errorf("secret_key_base changed from %s to %s", a, got)
	}

	cfg, err := os.ReadFile(filepath.Join("blog", "config", "config.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cfg), `SecretKeyBase string`) || !strings.Contains(string(cfg), "`mapstructure:\"secret_key_base\"`") {
		t.Errorf("config.go lacks SecretKeyBase:\n%s", cfg)
	}
	if strings.Contains(string(cfg), "requireSecret(c.Env, \"SECRET_KEY_BASE\"") {
		t.Error("config.go requires SECRET_KEY_BASE at boot")
	}
}
