package markers

import (
	"strings"
	"testing"
)

const server = `package controllers

import (
	"log/slog"

	"github.com/gin-gonic/gin"

	"example.com/blog/app/controllers/posts_controller"
	"example.com/blog/config"
)

type Server struct {
	Config config.Config
	Log    *slog.Logger

	Posts *posts_controller.Server
	// bogie:controllers
}
`

func TestInsertAboveMarkerWithItsIndent(t *testing.T) {
	out, changed, err := Insert([]byte(server), "x.go", "controllers", "Comments *comments_controller.Server")
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if !strings.Contains(string(out), "\tPosts *posts_controller.Server\n\tComments *comments_controller.Server\n\t// bogie:controllers") {
		t.Errorf("not inserted above the marker with a tab:\n%s", out)
	}
}

func TestInsertIsIdempotent(t *testing.T) {
	once, _, _ := Insert([]byte(server), "x.go", "controllers", "Comments *comments_controller.Server")
	twice, changed, err := Insert(once, "x.go", "controllers", "  Comments *comments_controller.Server  ")
	if err != nil || changed || string(twice) != string(once) {
		t.Errorf("second insert changed the file: changed=%v err=%v", changed, err)
	}
}

func TestInsertNamesAMissingOrDuplicatedMarker(t *testing.T) {
	_, _, err := Insert([]byte(server), "app/x.go", "routes", "line")
	if err == nil || !strings.Contains(err.Error(), "app/x.go") || !strings.Contains(err.Error(), "bogie:routes") {
		t.Errorf("missing marker: err = %v", err)
	}
	dup := server + "\n// bogie:controllers\n"
	_, _, err = Insert([]byte(dup), "app/x.go", "controllers", "line")
	if err == nil || !strings.Contains(err.Error(), "more than once") {
		t.Errorf("duplicated marker: err = %v", err)
	}
}

func TestRemoveByPrefix(t *testing.T) {
	out, changed := Remove([]byte(server), "Posts *posts_controller")
	if !changed || strings.Contains(string(out), "Posts *posts_controller") {
		t.Errorf("not removed:\n%s", out)
	}
	_, changed = Remove(out, "Posts *posts_controller")
	if changed {
		t.Error("removed something on the second pass")
	}
}

// gofmt aligns fields, so the inserted line's single space may have grown.
func TestRemoveIgnoresAlignment(t *testing.T) {
	aligned := strings.Replace(server, "\tPosts *posts_controller.Server", "\tPosts    *posts_controller.Server\n\tComments *comments_controller.Server", 1)
	out, changed := Remove([]byte(aligned), "Posts *posts_controller.Server")
	if !changed || strings.Contains(string(out), "posts_controller.Server") || !strings.Contains(string(out), "Comments *comments_controller.Server") {
		t.Errorf("aligned line not removed, or the wrong one was:\n%s", out)
	}
}

func TestAddImportThenFormatSortsIt(t *testing.T) {
	out, changed, err := AddImport([]byte(server), "example.com/blog/app/controllers/comments_controller")
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	out, err = Format(out)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	a := strings.Index(s, `"example.com/blog/app/controllers/comments_controller"`)
	b := strings.Index(s, `"example.com/blog/app/controllers/posts_controller"`)
	if a < 0 || b < 0 || a > b {
		t.Errorf("import not sorted into place:\n%s", s)
	}
	_, changed, _ = AddImport(out, "example.com/blog/app/controllers/comments_controller")
	if changed {
		t.Error("added an import that was already there")
	}
}

func TestPruneImportsDropsTheUnreferenced(t *testing.T) {
	src, _ := Remove([]byte(server), "Posts *posts_controller")
	out := string(PruneImports(src))
	if strings.Contains(out, "posts_controller") {
		t.Errorf("unreferenced import kept:\n%s", out)
	}
	if !strings.Contains(out, `"example.com/blog/config"`) || !strings.Contains(out, `"log/slog"`) {
		t.Errorf("a referenced import was dropped:\n%s", out)
	}
	if _, err := Format([]byte(out)); err != nil {
		t.Errorf("pruned file does not format: %v", err)
	}
}

// A versioned import path (.../pgx/v5) names a package by the segment
// before the version, not "v5" itself: pgx.Tx, never v5.Tx. Pruning must
// look for that name, or it drops an import still in use.
func TestPruneImportsIgnoresAComment(t *testing.T) {
	src := []byte(`package app

import (
	"example.com/blog/app/services/posts"
)

// server.Posts = controllers.NewPostsController(posts.New(store), log)
func f() {}
`)
	out := string(PruneImports(src))
	if strings.Contains(out, "services/posts") {
		t.Errorf("import kept because a comment mentioned it:\n%s", out)
	}
}

func TestPruneImportsKeepsAVersionedImportStillUsed(t *testing.T) {
	src := []byte(`package app

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type Application struct {
	Jobs *river.Client[pgx.Tx]
}
`)
	out := string(PruneImports(src))
	if !strings.Contains(out, `"github.com/jackc/pgx/v5"`) {
		t.Errorf("a referenced versioned import was dropped:\n%s", out)
	}
}

func TestCheck(t *testing.T) {
	if err := Check([]byte(server), "x.go", "controllers"); err != nil {
		t.Error(err)
	}
	if err := Check([]byte(server), "x.go", "routes"); err == nil {
		t.Error("missing marker passed")
	}
}

func TestAddImportToAFileWithoutABlock(t *testing.T) {
	cases := map[string]struct{ src, want string }{
		"no import at all": {"package config\n\ntype T struct{}\n", "package config\n\nimport \"time\"\n\ntype T struct{}\n"},
		"one single-line import": {"package config\n\nimport \"os\"\n\nvar _ = os.Args\n",
			"package config\n\nimport (\n\t\"os\"\n\t\"time\"\n)\n\nvar _ = os.Args\n"},
		"already there": {"package config\n\nimport \"time\"\n\nvar _ = time.Now\n", "package config\n\nimport \"time\"\n\nvar _ = time.Now\n"},
	}
	for name, tc := range cases {
		got, _, err := AddImport([]byte(tc.src), "time")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if string(got) != tc.want {
			t.Errorf("%s:\ngot  %q\nwant %q", name, got, tc.want)
		}
	}
	// Whatever shape it takes, the result still formats and parses.
	got, _, _ := AddImport([]byte("package config\n\ntype T struct{ D time.Duration }\n"), "time")
	if _, err := Format(got); err != nil {
		t.Errorf("result does not format: %v\n%s", err, got)
	}
}

func TestInsertSortedPutsAFieldWhereItsTagSorts(t *testing.T) {
	const src = "type Config struct {\n\tEnv string `mapstructure:\"-\"`\n\n\t// groups\n\tDatabase DatabaseConfig `mapstructure:\"database\"`\n\tServer   ServerConfig   `mapstructure:\"server\"`\n\t// bogie:config\n}\n"
	got, changed, err := InsertSorted([]byte(src), "config.go", "config", "Mail MailConfig `mapstructure:\"mail\"`")
	if err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	want := "type Config struct {\n\tEnv string `mapstructure:\"-\"`\n\n\t// groups\n\tDatabase DatabaseConfig `mapstructure:\"database\"`\n\tMail MailConfig `mapstructure:\"mail\"`\n\tServer   ServerConfig   `mapstructure:\"server\"`\n\t// bogie:config\n}\n"
	if string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	// After the last one, and again, which changes nothing (gofmt's padding
	// on the earlier line must not read as a different line).
	got, _, _ = InsertSorted(got, "config.go", "config", "Token TokenConfig `mapstructure:\"token\"`")
	if i, j := strings.Index(string(got), "Token"), strings.Index(string(got), "// bogie:config"); i < 0 || i > j || strings.Index(string(got), "Server") > i {
		t.Errorf("token not after server, above the marker:\n%s", got)
	}
	again, changed, _ := InsertSorted(got, "config.go", "config", "Token  TokenConfig  `mapstructure:\"token\"`")
	if changed || string(again) != string(got) {
		t.Error("a second insert changed the file")
	}
	// Before the first.
	got, _, _ = InsertSorted(got, "config.go", "config", "Auth AuthConfig `mapstructure:\"auth\"`")
	if strings.Index(string(got), "Auth") > strings.Index(string(got), "Database") || strings.Index(string(got), "Auth") < strings.Index(string(got), "// groups") {
		t.Errorf("auth not first of the groups:\n%s", got)
	}
}

// A statement over several lines (an assignment and its error check) goes
// in as written, and its first line is what makes a second insert a no-op:
// "if err != nil {" alone must not count as already there.
// gofmt pads a field to line up with a longer one inserted after it; the
// padded field is still the same line.
func TestInsertIsIdempotentOverGofmtPadding(t *testing.T) {
	src := "package c\n\ntype S struct {\n\tChat       *Chat\n\tLiveScores *LiveScores\n\t// bogie:controllers\n}\n"
	out, changed, err := Insert([]byte(src), "x.go", "controllers", "Chat *Chat")
	if err != nil || changed || string(out) != src {
		t.Errorf("a padded field was inserted again: changed=%v err=%v\n%s", changed, err, out)
	}
}

func TestInsertSeveralLinesIsIdempotentByTheFirst(t *testing.T) {
	src := "package app\n\nfunc f() error {\n\tvar err error\n\tif err != nil {\n\t\treturn err\n\t}\n\t// bogie:wire\n\treturn nil\n}\n"
	line := "x, err = start()\n\tif err != nil {\n\t\treturn err\n\t}"
	once, changed, err := Insert([]byte(src), "x.go", "wire", line)
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if !strings.Contains(string(once), "\tx, err = start()\n\tif err != nil {\n\t\treturn err\n\t}\n\t// bogie:wire") {
		t.Errorf("not inserted above the marker:\n%s", once)
	}
	twice, changed, err := Insert(once, "x.go", "wire", line)
	if err != nil || changed || string(twice) != string(once) {
		t.Errorf("second insert changed the file: changed=%v err=%v\n%s", changed, err, twice)
	}
}
