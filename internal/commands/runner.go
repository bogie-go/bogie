package commands

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const runnerUsage = `Usage: bogie runner FILE.go [args...]

Runs a Go file against the app: the same boot as the server (config, the
database, the store), then your code, compiled and run with go run. Real Go, so
generics, the slices and maps packages and everything else work. Not
interactive; for that, bogie console.

Already declared, at package level: ctx (ends on Ctrl-C), s (the store), q (the
sqlc queries) and db (the pool). Already imported: context, errors, fmt, maps,
os, slices, strconv, strings, time, the app's models and adapter, sqlc and
pgtype. os.Args[1:] are the args after the file.

The file is one of two shapes:

  Statements, run in order. Return an error to fail:

      post, err := s.CreatePost(ctx, models.Post{Title: "Hi"})
      if err != nil {
          return err
      }
      fmt.Println(post.ID)

  Declarations, with a function run for the entry point (the place for a
  generic function; add your own imports, they are merged with these):

      func run() error { ... }

Keep scripts in script/ (bogie g script NAME writes one): Go's own tools skip
that directory because each file starts with //go:build ignore, which the
runner ignores too. A file anywhere else works as well, /tmp/x.go included,
with or without a package clause. Never save one in the app root or a package
directory: a loose .go file there breaks go build.

A compile error names the line in your file.
`

// Runner handles `bogie runner FILE`.
func Runner(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		_, _ = fmt.Fprint(out, runnerUsage)
		if len(args) == 0 {
			return errors.New("runner: no file given")
		}
		return nil
	}
	// Absolute, because the compiler resolves a //line file name against the
	// temporary package's directory, not against where the user is.
	file, err := filepath.Abs(args[0])
	if err != nil {
		return fmt.Errorf("runner: %w", err)
	}
	scriptArgs := args[1:]

	src, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("runner: %w", err)
	}
	root, settings, err := devApp("runner")
	if err != nil {
		return err
	}
	script, err := wrapScript(string(src), file, settings.Module)
	if err != nil {
		return fmt.Errorf("runner: %s: %w", file, err)
	}
	main, err := renderDev("runner_main.go.tmpl", settings)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Join(root, devDir), 0o755); err != nil {
		return err
	}
	// One directory per run, inside the module so the app's own packages
	// resolve, removed however the run ends.
	dir, err := os.MkdirTemp(filepath.Join(root, devDir), "runner-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := writeIfChanged(filepath.Join(dir, "main.go"), main); err != nil {
		return err
	}
	if err := writeIfChanged(filepath.Join(dir, "script.go"), []byte(script)); err != nil {
		return err
	}

	rel := "./" + filepath.ToSlash(filepath.Join(devDir, filepath.Base(dir)))
	return runChild(root, append([]string{"go", "run", rel}, scriptArgs...), "runner", true)
}

// defaultImports is what a script has without asking, each with the use that
// keeps Go from calling it unused when the script does not touch it.
func defaultImports(module string) []scriptImport {
	return []scriptImport{
		{path: "context", use: "var _ = context.Background"},
		{path: "errors", use: "var _ = errors.Is"},
		{path: "fmt", use: "var _ = fmt.Sprint"},
		{path: "maps", use: "var _ = maps.Keys[map[string]int]"},
		{path: "os", use: "var _ = os.Exit"},
		{path: "slices", use: "var _ = slices.Contains[[]int]"},
		{path: "strconv", use: "var _ = strconv.Itoa"},
		{path: "strings", use: "var _ = strings.ToUpper"},
		{path: "time", use: "var _ = time.Now"},
		{path: "github.com/jackc/pgx/v5/pgtype", use: "var _ pgtype.Text"},
		{path: module + "/app/models", use: "var _ = models.ErrInvalid"},
		{path: module + "/db/adapter", use: "var _ *adapter.Store"},
		{path: module + "/db/sqlc", use: "var _ *sqlc.Queries"},
	}
}

type scriptImport struct {
	path string
	// use is a declaration that refers to the package; empty for an import
	// the script wrote itself, which is the script's to use.
	use  string
	name string // an alias, or "." or "_"
}

// A script that has a function or an import at the start of a line meant to
// be declarations, so a syntax error in it is reported as one rather than
// retried as statements.
var declarationIntent = regexp.MustCompile(`(?m)^(func|import)\s`)

// wrapScript turns what the user wrote into script.go: the default imports,
// then the user's text with its package clause and imports blanked out (not
// removed, so line numbers hold) and a //line directive so compile errors
// name the user's file and line.
func wrapScript(src, name, module string) (string, error) {
	imports := defaultImports(module)
	src = blankBuildLines(src)

	// "package main;" keeps the user's first line on line 1.
	const lead = "package main;"
	fset := token.NewFileSet()
	_, pkgErr := parser.ParseFile(fset, name, src, parser.PackageClauseOnly)
	hasPackage := pkgErr == nil
	text, offset := lead+src, len(lead)
	if hasPackage {
		text, offset = src, 0
	}
	file, err := parser.ParseFile(fset, name, text, parser.ParseComments)

	var blank [][2]int // byte ranges of src to blank out
	var body string
	switch {
	case err == nil:
		if file.Name.Name != "main" {
			return "", fmt.Errorf("package %s: a script is package main, or has no package clause", file.Name.Name)
		}
		if hasPackage {
			blank = append(blank, [2]int{fset.Position(file.Package).Offset, fset.Position(file.Name.End()).Offset})
		}
		hasRun := false
		for _, d := range file.Decls {
			switch d := d.(type) {
			case *ast.GenDecl:
				if d.Tok != token.IMPORT {
					continue
				}
				blank = append(blank, [2]int{fset.Position(d.Pos()).Offset, fset.Position(d.End()).Offset})
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.Name == "main" {
					return "", errors.New("it declares main, which the runner already has; declare run() error instead")
				}
				hasRun = hasRun || (d.Recv == nil && d.Name.Name == "run")
			}
		}
		if !hasRun {
			return "", errors.New("it declares functions but no `func run() error` to start from")
		}
		imports = mergeImports(imports, file.Imports)
		body = "//line " + name + ":1\n" + blankOut(src, blank, offset) + "\n"
	case hasPackage || declarationIntent.MatchString(src):
		return "", err
	default:
		// Statements: the body of run.
		body = "func run() error {\n//line " + name + ":1\n" + src + "\n\treturn nil\n}\n"
	}

	var b strings.Builder
	b.WriteString("// Code generated by `bogie runner` from " + filepath.Base(name) + ". DO NOT EDIT.\n\npackage main\n\nimport (\n")
	for _, imp := range imports {
		fmt.Fprintf(&b, "\t%s%q\n", spaced(imp.name), imp.path)
	}
	b.WriteString(")\n\n")
	for _, imp := range imports {
		if imp.use != "" {
			b.WriteString(imp.use + "\n")
		}
	}
	b.WriteString("\n" + body)
	return b.String(), nil
}

func spaced(name string) string {
	if name == "" {
		return ""
	}
	return name + " "
}

// mergeImports is the defaults the script did not import itself, then the
// script's own, so no package is imported twice into one file.
func mergeImports(defaults []scriptImport, own []*ast.ImportSpec) []scriptImport {
	have := map[string]bool{}
	var mine []scriptImport
	for _, spec := range own {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		imp := scriptImport{path: path}
		if spec.Name != nil {
			imp.name = spec.Name.Name
		}
		have[path] = true
		mine = append(mine, imp)
	}
	var out []scriptImport
	for _, d := range defaults {
		if !have[d.path] {
			out = append(out, d)
		}
	}
	sort.SliceStable(mine, func(i, j int) bool { return mine[i].path < mine[j].path })
	return append(out, mine...)
}

// blankOut overwrites the given byte ranges of src with spaces, keeping every
// newline, so what is left lines up with the user's file. offset is how far
// the parsed text was shifted from src.
func blankOut(src string, ranges [][2]int, offset int) string {
	b := []byte(src)
	for _, r := range ranges {
		for i := r[0] - offset; i < r[1]-offset && i < len(b); i++ {
			if i >= 0 && b[i] != '\n' {
				b[i] = ' '
			}
		}
	}
	return string(b)
}

// blankBuildLines overwrites the //go:build and // +build lines at the top of
// src, the header that keeps Go's tools away from a file in script/, with
// spaces. The wrapper is not that file, so the constraint means nothing to it,
// and a file's line numbers hold because nothing is removed.
func blankBuildLines(src string) string {
	lines := strings.SplitAfter(src, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "//go:build") || strings.HasPrefix(t, "// +build"):
			body := strings.TrimRight(l, "\r\n")
			lines[i] = strings.Repeat(" ", len(body)) + l[len(body):]
		case t == "" || strings.HasPrefix(t, "//"):
		default:
			return strings.Join(lines, "")
		}
	}
	return strings.Join(lines, "")
}
