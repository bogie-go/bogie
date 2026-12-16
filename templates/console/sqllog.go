package console

import (
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// This file is the console's SQL log: what one finished statement looks like
// on screen, and the switch that turns the printing on and off. Standard
// library only, like the rest of the package: the host feeds it from a pgx
// tracer (on its own pool) and from app.WithQueryLog (the store's), and the
// tool's tests run it as it is.

// maxArg is how much of one bound argument is shown. A text column can hold a
// page and a bytea a file; neither belongs on a screen.
const maxArg = 40

const (
	dim    = "\x1b[2m"
	red    = "\x1b[31m"
	endSGR = "\x1b[0m"
)

// sqlcName finds sqlc's leading `-- name: ListPosts :many` comment.
var sqlcName = regexp.MustCompile(`^\s*--\s*name:\s*(\w+)`)

// FormatQuery renders one finished statement the way a Rails console does:
//
//	ListPosts (1.2ms)  SELECT id, title FROM posts LIMIT $1  [20]
//
// The sqlc name comment, when there is one, becomes the label and is not
// repeated in the SQL; the SQL is one line whatever it was written as. A
// failed statement is followed by an `  ERROR: ...` line. With redact, the
// arguments are never printed (production data does not belong in a
// terminal's scrollback); with color the text is dimmed and the error red. The
// result has no trailing newline.
func FormatQuery(sql string, args []any, d time.Duration, err error, redact, color bool) string {
	name := ""
	if m := sqlcName.FindStringSubmatch(sql); m != nil {
		name = m[1]
	}
	// Drop the leading comment lines (the sqlc name among them); a comment
	// further in is the SQL's own and stays.
	body := sql
	for {
		trimmed := strings.TrimLeft(body, " \t\r\n")
		if !strings.HasPrefix(trimmed, "--") {
			body = trimmed
			break
		}
		nl := strings.IndexByte(trimmed, '\n')
		if nl < 0 {
			body = ""
			break
		}
		body = trimmed[nl+1:]
	}
	body = strings.Join(strings.Fields(body), " ")

	var b strings.Builder
	b.WriteString("  ")
	if name != "" {
		b.WriteString(name + " ")
	}
	b.WriteString("(" + formatDuration(d) + ")  " + body)
	switch {
	case len(args) == 0:
	case redact:
		b.WriteString("  [redacted]")
	default:
		parts := make([]string, len(args))
		for i, a := range args {
			parts[i] = formatArg(a)
		}
		b.WriteString("  [" + strings.Join(parts, ", ") + "]")
	}
	line := b.String()
	if color {
		line = dim + line + endSGR
	}
	if err != nil {
		// pgx's message already starts with "ERROR: "; keep just one.
		text := strings.Join(strings.Fields(err.Error()), " ")
		msg := "  ERROR: " + strings.TrimPrefix(text, "ERROR: ")
		if color {
			msg = red + msg + endSGR
		}
		line += "\n" + msg
	}
	return line
}

// formatDuration is milliseconds to one decimal below a second, seconds above:
// 0.4ms, 12.3ms, 1.2s.
func formatDuration(d time.Duration) string {
	if d >= time.Second {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return fmt.Sprintf("%.1fms", float64(d)/float64(time.Millisecond))
}

// formatArg shows one bound argument. sqlc hands pgx pgtype values (a Text, a
// UUID, a Timestamptz); they are database/sql/driver Valuers, so asking them
// for their value shows what the database receives, not a struct.
func formatArg(a any) string {
	if v, ok := a.(driver.Valuer); ok {
		a = valueOf(v)
	}
	switch v := a.(type) {
	case nil:
		return "NULL"
	case string:
		return quoteShort(v)
	case []byte:
		if utf8.RuneCount(v) <= maxArg && utf8.Valid(v) {
			return strconv.Quote(string(v))
		}
		return fmt.Sprintf("%s (%d bytes)", quoteShort(string(v)), len(v))
	case time.Time:
		return strconv.Quote(v.Format(time.RFC3339Nano))
	default:
		return shorten(fmt.Sprint(v))
	}
}

// valueOf is v.Value(), with a nil pointer receiver or a failing Value both
// shown as what they are rather than crashing the log.
func valueOf(v driver.Valuer) (out any) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	got, err := v.Value()
	if err != nil {
		return "!" + err.Error()
	}
	return got
}

// quoteShort quotes s, cutting it to maxArg runes with "..." inside the quotes.
func quoteShort(s string) string {
	return strconv.Quote(shorten(s))
}

func shorten(s string) string {
	if utf8.RuneCountInString(s) <= maxArg {
		return s
	}
	r := []rune(s)
	return string(r[:maxArg]) + "..."
}

// SQLLog prints finished statements to Out when it is on, and does nothing
// when it is off. The host creates one, switches it on only after start-up
// (so Boot's migrations and pings stay quiet) and hands Log to both the
// store's query log and its own pool's tracer, which call it from whichever
// goroutine ran the query.
type SQLLog struct {
	// Out is where lines go: stderr, so piped results stay clean.
	Out io.Writer
	// Color dims the lines. Set it as Session.Color is set.
	Color bool
	// Redact withholds the arguments, for production. Set it before the log is
	// switched on.
	Redact bool

	on atomic.Bool
	mu sync.Mutex
}

// On reports whether statements are being printed.
func (l *SQLLog) On() bool { return l.on.Load() }

// Set switches printing on or off.
func (l *SQLLog) Set(on bool) { l.on.Store(on) }

// Log is the callback: app.WithQueryLog and adapter.WithQueryLog take it.
func (l *SQLLog) Log(sql string, args []any, d time.Duration, err error) {
	if !l.on.Load() {
		return
	}
	line := FormatQuery(sql, args, d, err, l.Redact, l.Color)
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = fmt.Fprintln(l.Out, line)
}

// ErrSQLFlags is what both --sql and --no-sql give.
var ErrSQLFlags = errors.New("--sql and --no-sql contradict each other: give one")

// SQLDefault decides whether SQL logging starts on: at a terminal it does, as
// in a Rails console; piped it does not, so a script's stderr is its own;
// --sql and --no-sql override either way, and both at once is an error.
func SQLDefault(interactive, sqlFlag, noSQLFlag bool) (bool, error) {
	switch {
	case sqlFlag && noSQLFlag:
		return false, ErrSQLFlags
	case sqlFlag:
		return true, nil
	case noSQLFlag:
		return false, nil
	}
	return interactive, nil
}
