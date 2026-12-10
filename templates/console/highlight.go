package console

import (
	"go/scanner"
	"go/token"
	"strings"
)

// Plan decides how a session talks to the terminal. It is a function of
// plain values so the decision is tested, not guessed at: edit is whether to
// use a line editor (history, arrow keys, live colors), color whether to paint.
//
// Piped input or output gets neither, so a script's output stays the bytes
// the code printed and bin/ci can compare it. TERM=dumb gets no editor, as it
// cannot move a cursor. NO_COLOR (any non-empty value, no-color.org) turns the
// colors off and leaves the editor.
func Plan(stdinTTY, stdoutTTY bool, getenv func(string) string) (edit, color bool) {
	edit = stdinTTY && stdoutTTY && getenv("TERM") != "dumb"
	color = edit && getenv("NO_COLOR") == ""
	return edit, color
}

// The few SGR codes the highlighter uses.
const (
	reset   = "\x1b[0m"
	keyword = "\x1b[35m" // magenta
	str     = "\x1b[32m" // green
	number  = "\x1b[33m" // yellow
	comment = "\x1b[90m" // grey
	builtin = "\x1b[36m" // cyan
)

// builtins are the predeclared names worth a color of their own.
var builtins = map[string]bool{
	"true": true, "false": true, "nil": true, "iota": true,
	"error": true, "string": true, "int": true, "bool": true, "any": true,
}

// Highlight returns src with ANSI colors on its Go tokens: keywords, strings
// and runes, numbers, comments and a few predeclared names. Everything
// between tokens, whitespace included, and anything the scanner cannot read
// (a half-typed string, a stray byte) is copied as it is, so removing the
// escapes gives src back exactly. It is for the prompt, which is shown a line
// at a time and often not valid Go yet; the %#v value of a result is mostly
// Go syntax too, which is why it serves both.
func Highlight(src string) string {
	// The scanner rewrites a carriage return out of its literals, which would
	// misplace the escapes; a prompt line has none.
	if strings.ContainsRune(src, '\r') {
		return src
	}
	fset := token.NewFileSet()
	file := fset.AddFile("", fset.Base(), len(src))
	var s scanner.Scanner
	s.Init(file, []byte(src), func(token.Position, string) {}, scanner.ScanComments)

	var b strings.Builder
	copied := 0
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok == token.SEMICOLON && lit == "\n" {
			continue // the scanner's own, not typed
		}
		text := lit
		if text == "" {
			text = tok.String()
		}
		start := file.Offset(pos)
		if start < copied || start+len(text) > len(src) || src[start:start+len(text)] != text {
			continue
		}
		code := ""
		switch {
		case tok.IsKeyword():
			code = keyword
		case tok == token.STRING || tok == token.CHAR:
			code = str
		case tok == token.INT || tok == token.FLOAT || tok == token.IMAG:
			code = number
		case tok == token.COMMENT:
			code = comment
		case tok == token.IDENT && builtins[text]:
			code = builtin
		}
		if code == "" {
			continue
		}
		b.WriteString(src[copied:start])
		b.WriteString(code + text + reset)
		copied = start + len(text)
	}
	b.WriteString(src[copied:])
	return b.String()
}
