package commands

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// What `bogie console` and `bogie runner` need in an app, beyond what the
// template merge brings (app/boot.go, script/README.md, the ignore files, the
// rewired app/application.go). app:update merges files; these are the edits a
// merge cannot make or cannot be trusted to make: an ignore file the user has
// edited, and a go.mod, which is never merged.

// consoleEdit is one targeted change app:update makes outside the merge.
type consoleEdit struct {
	path    string // slash path, relative to the app
	op      op     // opInsert or opRemove
	what    string // after "path: " in the report line
	content []byte // the whole file as it should be
}

const (
	opInsert op = "insert"
	opRemove op = "remove"
)

// ignoreSpec is a file that must keep `.bogie/` out of git or the image.
type ignoreSpec struct {
	path    string
	spelled []string // lines that already do the job
	add     string   // what is appended, comment included
	line    string   // the line itself, for the report
}

var consoleIgnores = []ignoreSpec{
	{
		path:    ".gitignore",
		spelled: []string{"/.bogie/", ".bogie/", "/.bogie", ".bogie"},
		add: "\n# What `bogie console` and `bogie runner` generate while they work: a host\n" +
			"# binary and its symbol tables, and a script's wrapper. Never committed.\n/.bogie/\n",
		line: "/.bogie/",
	},
	{
		path:    ".dockerignore",
		spelled: []string{"/.bogie/", ".bogie/", "/.bogie", ".bogie"},
		add:     "\n# The console and runner are development tools; the image never carries them.\n.bogie/\n",
		line:    ".bogie/",
	},
}

// ignoreEdits returns, for each ignore file that exists in files (the app as
// it will be once the merge is written) and does not yet ignore .bogie/, the
// file with the line appended. A file the app does not have is left alone, as
// a deleted template file is everywhere else, and one with conflict markers is
// never touched: the report for it already says to resolve it.
func ignoreEdits(files map[string][]byte) []consoleEdit {
	var edits []consoleEdit
	for _, spec := range consoleIgnores {
		src, ok := files[spec.path]
		if !ok || hasConflictMarkers(src) {
			continue
		}
		has := false
		for _, l := range strings.Split(string(src), "\n") {
			l = strings.TrimSpace(l)
			for _, s := range spec.spelled {
				if l == s {
					has = true
				}
			}
		}
		if has {
			continue
		}
		out := string(src)
		if out != "" && !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		edits = append(edits, consoleEdit{spec.path, opInsert, spec.line, []byte(out + spec.add)})
	}
	return edits
}

const (
	yaegiModulePath = "github.com/traefik/yaegi"
	yaegiToolPath   = "github.com/traefik/yaegi/cmd/yaegi"
)

// yaegiCommentStart opens the comment a160fb9's go.mod template wrote above
// its tool block, which says yaegi is a tool of the app.
const yaegiCommentStart = "// yaegi is the interpreter behind `bogie console`."

// consoleGoModComment replaces it: where the console's libraries live now.
const consoleGoModComment = "// The interpreter and line editor behind `bogie console` are not here: the\n" +
	"// console host is a module of its own under .bogie/ (see bogie console), so\n" +
	"// nothing in this go.mod can drag them into the deployed binary.\n"

// dropYaegi removes yaegi from a go.mod: its `tool` line (alone, or inside a
// tool block, which goes with its last entry), its `require` line (alone, or
// inside a require block), and the comment a160fb9 wrote about it, which it
// replaces with the current wording. Everything else, spacing and comments
// included, stays byte for byte. what lists what was removed, in file order;
// nothing changes when what is empty.
func dropYaegi(src []byte) (out []byte, what []string) {
	lines := strings.SplitAfter(string(src), "\n")
	kept := make([]string, 0, len(lines))
	block := "" // "require", "tool" or "": the block the line is in
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		t := strings.TrimSpace(line)
		switch {
		case block != "" && t == ")":
			block = ""
		case block == "" && (t == "require (" || t == "tool ("):
			block = strings.TrimSuffix(t, " (")
		case block == "" && strings.HasPrefix(t, "tool "):
			if strings.TrimSpace(strings.TrimPrefix(t, "tool ")) == yaegiToolPath {
				what = append(what, "tool "+yaegiToolPath)
				continue
			}
		case block == "" && strings.HasPrefix(t, "require "):
			if f := strings.Fields(strings.TrimPrefix(t, "require ")); len(f) > 0 && f[0] == yaegiModulePath {
				what = append(what, "require "+yaegiModulePath)
				continue
			}
		case block == "tool" && t == yaegiToolPath:
			what = append(what, "tool "+yaegiToolPath)
			continue
		case block == "require":
			if f := strings.Fields(t); len(f) > 0 && f[0] == yaegiModulePath {
				what = append(what, "require "+yaegiModulePath)
				continue
			}
		case strings.HasPrefix(t, yaegiCommentStart):
			// The whole comment block, and the bare "//" line that set it
			// off from the comment above.
			if n := len(kept); n > 0 && strings.TrimSpace(kept[n-1]) == "//" {
				kept = kept[:n-1]
			}
			for i+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i+1]), "//") {
				i++
			}
			// Dropped, and its replacement joined to the comment above it, as
			// the template has it, only when something else was removed too.
			kept = append(kept, "//\n"+consoleGoModComment)
			continue
		}
		kept = append(kept, line)
	}
	if len(what) == 0 {
		return src, nil
	}
	return emptyBlocks(kept), what
}

// emptyBlocks drops a `tool (` or `require (` block that the removal left
// with nothing inside.
func emptyBlocks(lines []string) []byte {
	var out []string
	for i := 0; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if (t == "tool (" || t == "require (") && i+1 < len(lines) && strings.TrimSpace(lines[i+1]) == ")" {
			i++
			continue
		}
		out = append(out, lines[i])
	}
	return []byte(strings.Join(out, ""))
}

// importsYaegi reports whether any Go file of the app's own, outside the dev
// directory, imports yaegi: then the require is the app's, not the console's.
func importsYaegi(root string) bool {
	found := false
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || found {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".bogie", "tmp", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		if b, err := os.ReadFile(p); err == nil && bytes.Contains(b, []byte(`"`+yaegiModulePath)) {
			found = true
		}
		return nil
	})
	return found
}

// consoleEdits plans, reports and (when write) makes the edits above. ours is
// the app as it is, results the merge's decisions; the plan is made against
// the two together.
func consoleEdits(root string, results []result, ours map[string][]byte, write bool, say func(string, ...any)) error {
	after := make(map[string][]byte, len(ours))
	for p, b := range ours {
		after[p] = b
	}
	for _, r := range results {
		if r.content != nil {
			after[r.path] = r.content
		}
	}
	for _, e := range ignoreEdits(after) {
		say("%12s  %s: %s\n", e.op, e.path, e.what)
		if write {
			if err := os.WriteFile(filepath.Join(root, e.path), e.content, 0o644); err != nil {
				return err
			}
		}
	}

	src, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return nil // appRoot found the app by its marker; a missing go.mod is for go to say
	}
	out, what := dropYaegi(src)
	if len(what) == 0 {
		return nil
	}
	if importsYaegi(root) {
		say("%12s  go.mod: yaegi is imported by this app's own code, so it stays\n", "skip")
		return nil
	}
	for _, w := range what {
		say("%12s  go.mod: %s\n", opRemove, w)
	}
	if write {
		return os.WriteFile(filepath.Join(root, "go.mod"), out, 0o644)
	}
	return nil
}
