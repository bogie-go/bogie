package console

import (
	"bytes"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestFormatQueryNamesTheSqlcQueryAndCollapsesTheSQL(t *testing.T) {
	sql := "-- name: ListPosts :many\nSELECT id,\n       title\n  FROM posts\n LIMIT $1\n"
	got := FormatQuery(sql, []any{int32(20)}, 1200*time.Microsecond, nil, false, false)
	want := "  ListPosts (1.2ms)  SELECT id, title FROM posts LIMIT $1  [20]"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestFormatQueryWithoutAName(t *testing.T) {
	got := FormatQuery("select count(*) from goose_db_version", nil, 400*time.Microsecond, nil, false, false)
	if want := "  (0.4ms)  select count(*) from goose_db_version"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestFormatQueryKeepsACommentInsideTheSQL(t *testing.T) {
	got := FormatQuery("select 1 -- one\n", nil, time.Millisecond, nil, false, false)
	if !strings.Contains(got, "select 1 -- one") {
		t.Errorf("got %q", got)
	}
}

func TestFormatDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		400 * time.Microsecond:   "0.4ms",
		12300 * time.Microsecond: "12.3ms",
		123 * time.Millisecond:   "123.0ms",
		1200 * time.Millisecond:  "1.2s",
	} {
		if got := formatDuration(d); got != want {
			t.Errorf("%v: %s, want %s", d, got, want)
		}
	}
}

func TestFormatQueryArguments(t *testing.T) {
	long := strings.Repeat("x", 100)
	blob := bytes.Repeat([]byte{0xff}, 5000)
	args := []any{
		"Hi", long, nil, true, 1.5, int64(7),
		pgtype.Text{String: "pg", Valid: true}, pgtype.Text{},
		time.Date(2026, 12, 11, 1, 2, 3, 0, time.UTC),
		blob, []byte("small"),
	}
	got := FormatQuery("select 1", args, time.Millisecond, nil, false, false)
	for _, want := range []string{
		`"Hi"`, `"` + strings.Repeat("x", 40) + `..."`, "NULL", "true", "1.5", "7", `"pg"`,
		`"2026-12-11T01:02:03Z"`, "(5000 bytes)", `"small"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %s:\n%s", want, got)
		}
	}
	if strings.Contains(got, strings.Repeat("x", 41)) || len(got) > 400 {
		t.Errorf("long values were not truncated (%d bytes)", len(got))
	}
}

func TestFormatQueryTruncatesOnRunes(t *testing.T) {
	got := FormatQuery("select 1", []any{strings.Repeat("é", 60)}, time.Millisecond, nil, false, false)
	if !strings.Contains(got, strings.Repeat("é", 40)+`..."`) {
		t.Errorf("got %q", got)
	}
}

func TestFormatQueryErrorLine(t *testing.T) {
	err := errors.New("ERROR: relation \"nope\" does not exist\n (SQLSTATE 42P01)")
	got := FormatQuery("select * from nope", nil, time.Millisecond, err, false, false)
	lines := strings.Split(got, "\n")
	if len(lines) != 2 || lines[1] != `  ERROR: relation "nope" does not exist (SQLSTATE 42P01)` {
		t.Errorf("got %q", got)
	}
}

func TestFormatQueryColorIsDimAndPlainHasNoEscapes(t *testing.T) {
	plain := FormatQuery("select 1", nil, time.Millisecond, errors.New("x"), false, false)
	if strings.Contains(plain, "\x1b") {
		t.Errorf("plain output has escapes: %q", plain)
	}
	col := FormatQuery("select 1", nil, time.Millisecond, errors.New("x"), false, true)
	if !strings.HasPrefix(col, dim) || !strings.Contains(col, red+"  ERROR: x") {
		t.Errorf("color output: %q", col)
	}
	if strip := strings.NewReplacer(dim, "", red, "", endSGR, "").Replace(col); strip != plain {
		t.Errorf("color differs from plain beyond escapes: %q vs %q", strip, plain)
	}
}

func TestFormatQueryRedactsArgumentsInProduction(t *testing.T) {
	got := FormatQuery("insert into users (email) values ($1)", []any{"secret@example.com"}, time.Millisecond, nil, true, false)
	if strings.Contains(got, "secret") || !strings.Contains(got, "[redacted]") || !strings.Contains(got, "(1.0ms)") {
		t.Errorf("got %q", got)
	}
	if got := FormatQuery("select 1", nil, time.Millisecond, nil, true, false); strings.Contains(got, "redacted") {
		t.Errorf("no args, nothing to redact: %q", got)
	}
}

func TestSQLLogPrintsOnlyWhenOn(t *testing.T) {
	var out bytes.Buffer
	l := &SQLLog{Out: &out}
	l.Log("select 1", nil, time.Millisecond, nil)
	if out.Len() != 0 || l.On() {
		t.Fatalf("printed while off: %q", out.String())
	}
	l.Set(true)
	l.Log("select 2", nil, time.Millisecond, nil)
	l.Redact = true
	l.Log("select $1", []any{"pw"}, time.Millisecond, nil)
	want := "  (1.0ms)  select 2\n  (1.0ms)  select $1  [redacted]\n"
	if out.String() != want {
		t.Errorf("got %q want %q", out.String(), want)
	}
}

func TestSQLLogIsSafeForConcurrentUse(t *testing.T) {
	var out bytes.Buffer
	l := &SQLLog{Out: &out}
	l.Set(true)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); l.Log("select 1", nil, time.Millisecond, nil) }()
	}
	wg.Wait()
	if n := strings.Count(out.String(), "\n"); n != 20 {
		t.Errorf("%d lines", n)
	}
}

func TestSQLDefault(t *testing.T) {
	cases := []struct {
		interactive, sql, noSQL bool
		want                    bool
		err                     bool
	}{
		{true, false, false, true, false},
		{false, false, false, false, false},
		{true, false, true, false, false},
		{false, true, false, true, false},
		{true, true, true, false, true},
		{false, true, true, false, true},
	}
	for _, c := range cases {
		got, err := SQLDefault(c.interactive, c.sql, c.noSQL)
		if got != c.want || (err != nil) != c.err {
			t.Errorf("%+v: got %v, %v", c, got, err)
		}
	}
}

// toggle is a SQLSwitch that is only a bool.
type toggle struct{ on bool }

func (t *toggle) On() bool    { return t.on }
func (t *toggle) Set(on bool) { t.on = on }

func TestSessionSQLCommandsToggleAndAnswerThemselves(t *testing.T) {
	sw := &toggle{on: true}
	ev := &fake{values: map[string]any{"1": 1}}
	out, errOut, failed := run(t, Session{SQL: sw, Echo: true}, "sql\nsql off\nsql\n1\nsql on\nsql\n", ev)
	want := "> sql\nsql logging: on (sql off to stop)\n" +
		"> sql off\nsql logging: off (sql on to start)\n" +
		"> sql\nsql logging: off (sql on to start)\n" +
		"> 1\n=> 1\n" +
		"> sql on\nsql logging: on (sql off to stop)\n" +
		"> sql\nsql logging: on (sql off to stop)\n"
	if out != want || errOut != "" || failed != 0 {
		t.Fatalf("out=%q\nwant %q\nerr=%q failed=%d", out, want, errOut, failed)
	}
	if !sw.on {
		t.Error("the switch was not left on")
	}
	if len(ev.seen) != 1 {
		t.Errorf("the interpreter saw %q: sql is the loop's, not Go", ev.seen)
	}
}

func TestSessionSQLWithoutASwitchSaysHowToStartIt(t *testing.T) {
	out, _, failed := run(t, Session{}, "sql\nsql on\n", &fake{})
	if out != "sql logging: off (start with --sql)\nsql logging: off (start with --sql)\n" || failed != 0 {
		t.Fatalf("out=%q failed=%d", out, failed)
	}
}

func TestSQLWordInsideAStatementIsGo(t *testing.T) {
	ev := &fake{}
	run(t, Session{SQL: &toggle{}}, "func f() {\nsql\n}\n", ev)
	if len(ev.seen) == 0 || !strings.Contains(ev.seen[len(ev.seen)-1], "sql") {
		t.Errorf("seen %q", ev.seen)
	}
}

func TestHelpMentionsSQL(t *testing.T) {
	if got := Help("blog", "", ""); !strings.Contains(got, "sql off") || !strings.Contains(got, "--no-sql") {
		t.Errorf("help lacks the sql command:\n%s", got)
	}
}
