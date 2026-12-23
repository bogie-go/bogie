package commands

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
