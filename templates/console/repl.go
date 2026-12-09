// Package console is the read-eval-print loop behind `bogie console`.
//
// It knows nothing about the app or about any interpreter: the interpreter is
// an Evaluator, so yaegi can be replaced (yaegi v2, ixgo) without touching the
// loop. Bogie never links this package. `bogie console` copies this one file,
// with its package clause changed to main, next to the generated host under
// .bogie/console in the app, so it is also ordinary Go that the tool's own
// tests run against a fake Evaluator. Standard library only.
package console

import (
	"bufio"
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
}

// Run reads lines until the input ends, evaluates each complete chunk and
// prints its value. It returns how many chunks failed, so a piped run can exit
// non-zero when a line did not work.
func (s Session) Run(ev Evaluator) (failed int) {
	sc := bufio.NewScanner(s.In)
	sc.Buffer(make([]byte, 0, 64*1024), 4<<20)

	var pending strings.Builder
	prompt := func() {
		if !s.Prompt {
			return
		}
		if pending.Len() == 0 {
			_, _ = fmt.Fprint(s.Out, "> ")
		} else {
			_, _ = fmt.Fprint(s.Out, ". ")
		}
	}

	prompt()
	for sc.Scan() {
		line := sc.Text()
		if pending.Len() == 0 && (strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "//") || strings.HasPrefix(strings.TrimSpace(line), "#")) {
			// Blank lines and comments are for the reader of a script.
			if s.Echo {
				_, _ = fmt.Fprintln(s.Out, line)
			}
			prompt()
			continue
		}
		if s.Echo {
			lead := "> "
			if pending.Len() > 0 {
				lead = ". "
			}
			_, _ = fmt.Fprintln(s.Out, lead+line)
		}
		pending.WriteString(line)
		pending.WriteString("\n")
		src := pending.String()

		value, ok, err := ev.Eval(src)
		if err != nil && ev.Incomplete(err) {
			prompt()
			continue
		}
		pending.Reset()
		if err != nil {
			failed++
			_, _ = fmt.Fprintln(s.Err, "error:", err)
		} else if ok && echoes(src) {
			_, _ = fmt.Fprintf(s.Out, "=> %#v\n", value)
		}
		prompt()
	}
	if pending.Len() > 0 {
		failed++
		_, _ = fmt.Fprintln(s.Err, "error: input ended inside an unfinished statement")
	}
	if err := sc.Err(); err != nil {
		failed++
		_, _ = fmt.Fprintln(s.Err, "error:", err)
	}
	return failed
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
