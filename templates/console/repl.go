// Package console is the read-eval-print loop behind `bogie console`.
//
// It knows nothing about the app or about any interpreter: the interpreter is
// an Evaluator, so yaegi can be replaced (yaegi v2, ixgo) without touching the
// loop. Bogie never links this package. `bogie console` copies this one file,
// with its package clause changed to main, next to the generated host under
// .bogie/console in the app, so it is also ordinary Go that the tool's own
// tests run against a fake Evaluator. Standard library only: the line editor
// and the interpreter are the host's, behind LineReader and Evaluator.
package console

import (
	"bufio"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"io"
	"strings"
)

// Evaluator runs Go source one chunk at a time and remembers what each chunk
// declared, so the next one can use it.
type Evaluator interface {
	// Eval runs src, which is one complete statement, declaration or
	// expression. ok reports whether it produced a value worth showing; a
	// statement does not.
	Eval(src string) (value any, ok bool, err error)
	// Incomplete reports whether err means src stopped early (an open brace,
	// an unfinished call), so the loop should read another line and try the
	// whole of it again.
	Incomplete(err error) bool
}

// LineReader reads one line at a prompt, with whatever editing (history,
// arrow keys, Ctrl-A and Ctrl-E, colors) the host provides. Piped input does
// not use one: the loop reads it plainly.
type LineReader interface {
	// ReadLine shows prompt and returns what was typed, without the newline.
	// It returns io.EOF when the person ends the input (Ctrl-D) and
	// ErrInterrupt when they abandon the line (Ctrl-C).
	ReadLine(prompt string) (string, error)
}

// ErrInterrupt is what a LineReader returns for Ctrl-C: the line, and any
// statement it continued, is dropped and the prompt comes back.
var ErrInterrupt = errors.New("interrupted")

// Session is one run of the loop.
type Session struct {
	In  io.Reader
	Out io.Writer
	// Err receives errors, so a script's results can be piped without them.
	Err io.Writer
	// Prompt writes "> " and ". " and the banner's company. Interactive
	// sessions set it; piped ones leave it off so the output is only results.
	Prompt bool
	// Echo repeats each input line before its result, as a transcript wants.
	Echo bool
	// Lines, when set, is where lines come from instead of In, and it draws
	// the prompts itself (Prompt and Echo are not used). Set only at a
	// terminal.
	Lines LineReader
	// Label names the app at the prompt, as in "blog(dev):001> ". Empty gives
	// the bare "> " and ". ".
	Label string
	// Help is what the word help prints. The loop answers it, not the
	// interpreter, so it works whatever the interpreter can do.
	Help string
	// Color paints the values the loop prints. Set only at a terminal, and
	// never when NO_COLOR is (see Plan).
	Color bool
	// SQL is the switch behind the words sql, sql on and sql off. The loop
	// answers them, like help. Nil when the host has no query log to switch;
	// the word then says so.
	SQL SQLSwitch
}

// SQLSwitch is the host's SQL log as the loop sees it. *SQLLog is one.
type SQLSwitch interface {
	On() bool
	Set(on bool)
}

// Run reads lines until the input ends, evaluates each complete chunk and
// prints its value. It returns how many chunks failed, so a piped run can exit
// non-zero when a line did not work.
func (s Session) Run(ev Evaluator) (failed int) {
	var pending strings.Builder
	next, scanErr := s.reader()

	// n numbers the lines typed, as irb does, so a statement that runs over
	// three lines shows 001, 002 and 003.
	n := 1
loop:
	for {
		prompt := s.prompt(n, pending.Len() > 0)
		line, err := next(prompt)
		if errors.Is(err, ErrInterrupt) {
			pending.Reset()
			continue
		}
		if err != nil {
			break
		}
		if pending.Len() == 0 {
			switch strings.TrimSpace(line) {
			case "exit", "quit", "exit()", "quit()":
				break loop
			case "sql", "sql on", "sql off":
				if s.Echo {
					_, _ = fmt.Fprintln(s.Out, "> "+line)
				}
				_, _ = fmt.Fprintln(s.Out, s.sqlCommand(strings.TrimSpace(line)))
				continue
			case "help", "help()":
				if s.Echo {
					_, _ = fmt.Fprintln(s.Out, "> "+line)
				}
				if s.Help != "" {
					_, _ = fmt.Fprint(s.Out, s.Help)
				}
				continue
			}
		}
		if pending.Len() == 0 && (strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "//") || strings.HasPrefix(strings.TrimSpace(line), "#")) {
			// Blank lines and comments are for the reader of a script.
			if s.Echo {
				_, _ = fmt.Fprintln(s.Out, line)
			}
			continue
		}
		if s.Echo {
			lead := "> "
			if pending.Len() > 0 {
				lead = ". "
			}
			_, _ = fmt.Fprintln(s.Out, lead+line)
		}
		n++
		pending.WriteString(line)
		pending.WriteString("\n")
		src := pending.String()

		value, ok, err := ev.Eval(src)
		if err != nil && ev.Incomplete(err) {
			continue
		}
		pending.Reset()
		if err != nil {
			failed++
			_, _ = fmt.Fprintln(s.Err, "error:", err)
		} else if ok && echoes(src) {
			shown := fmt.Sprintf("%#v", value)
			if s.Color {
				shown = Highlight(shown)
			}
			_, _ = fmt.Fprintf(s.Out, "=> %s\n", shown)
		}
	}
	if pending.Len() > 0 {
		failed++
		_, _ = fmt.Fprintln(s.Err, "error: input ended inside an unfinished statement")
	}
	if err := scanErr(); err != nil {
		failed++
		_, _ = fmt.Fprintln(s.Err, "error:", err)
	}
	return failed
}

// sqlCommand answers sql, sql on and sql off, and says what the state is now.
func (s Session) sqlCommand(line string) string {
	if s.SQL == nil {
		return "sql logging: off (start with --sql)"
	}
	switch line {
	case "sql on":
		s.SQL.Set(true)
	case "sql off":
		s.SQL.Set(false)
	}
	if s.SQL.On() {
		return "sql logging: on (sql off to stop)"
	}
	return "sql logging: off (sql on to start)"
}

// prompt is what to show before reading line n. With a Label it is
// "blog(dev):001> ", or "blog(dev):002* " while a statement is unfinished.
func (s Session) prompt(n int, continuing bool) string {
	if s.Label == "" {
		if continuing {
			return ". "
		}
		return "> "
	}
	mark := ">"
	if continuing {
		mark = "*"
	}
	return fmt.Sprintf("%s:%03d%s ", s.Label, n, mark)
}

// EnvShort is the environment's name as it appears in the prompt:
// development is dev and production prod, as in a Rails console.
func EnvShort(env string) string {
	switch env {
	case "development":
		return "dev"
	case "production":
		return "prod"
	}
	return env
}

// reader returns the function that fetches the next line, and one that reports
// what stopped it, other than the end of the input. Without Lines it is the
// plain read the loop always had: a scanner over In, with the prompt written
// to Out when Prompt is set.
func (s Session) reader() (next func(prompt string) (string, error), readErr func() error) {
	if s.Lines != nil {
		var failure error
		return func(prompt string) (string, error) {
				line, err := s.Lines.ReadLine(prompt)
				if err != nil && !errors.Is(err, ErrInterrupt) && !errors.Is(err, io.EOF) {
					failure = err
				}
				return line, err
			}, func() error {
				return failure
			}
	}
	sc := bufio.NewScanner(s.In)
	sc.Buffer(make([]byte, 0, 64*1024), 4<<20)
	return func(prompt string) (string, error) {
		if s.Prompt {
			_, _ = fmt.Fprint(s.Out, prompt)
		}
		if !sc.Scan() {
			return "", io.EOF
		}
		return sc.Text(), nil
	}, sc.Err
}

// echoes reports whether src is a bare expression whose value the loop shows,
// the way a REPL does. An assignment, a declaration or a statement is not,
// whatever the interpreter happens to hand back for it, and neither is a call
// to one of fmt's printers: Println's byte count is noise, not an answer.
func echoes(src string) bool {
	expr, err := parser.ParseExpr(strings.TrimSpace(src))
	if err != nil {
		return false
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return true
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return true
	}
	pkg, ok := sel.X.(*ast.Ident)
	printing := ok && pkg.Name == "fmt" && (strings.HasPrefix(sel.Sel.Name, "Print") || strings.HasPrefix(sel.Sel.Name, "Fprint"))
	return !printing
}
