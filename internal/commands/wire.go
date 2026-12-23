package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bogie-go/bogie/internal/generate"
	"github.com/bogie-go/bogie/internal/markers"
	"github.com/bogie-go/bogie/internal/scaffold"
)

// rootServerFile is the root Server file this app has: server.go when it
// exists, otherwise the legacy application.go, otherwise server.go so a
// missing-file error names the current layout. An app that already ran
// app:update, or that bogie new made, has server.go; one that has not
// updated yet still has application.go, and generators keep wiring into it.
func rootServerFile(root string) string {
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(generate.RootServerFile))); err == nil {
		return generate.RootServerFile
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(generate.LegacyRootServerFile))); err == nil {
		return generate.LegacyRootServerFile
	}
	return generate.RootServerFile
}

// resolveRootServerWires points every root-Server wire at the file this
// app actually has.
func resolveRootServerWires(root string, wires []generate.Wire) []generate.Wire {
	file := rootServerFile(root)
	out := make([]generate.Wire, len(wires))
	for i, w := range wires {
		if w.File == generate.RootServerFile || w.File == generate.LegacyRootServerFile {
			w.File = file
		}
		out[i] = w
	}
	return out
}

// wire inserts each line above its marker, adds the import it needs, and
// formats the file. Every file is checked for its marker before any file is
// written, so a missing marker means nothing changed anywhere. Several lines
// may go into one file (a namespace's construction, then its controller's),
// so each file is read once, every line inserted, and the file written once.
// pending holds the files this run would have written under --pretend, so a
// line can still be planned into a file that is new in the same run.
func wire(root string, wires []generate.Wire, pending map[string][]byte, pretend bool, report func(scaffold.Action)) error {
	wires = resolveRootServerWires(root, wires)
	type edit struct {
		content []byte
		changed bool
	}
	files := map[string]*edit{}
	var order []string
	ops := make([]scaffold.Op, len(wires))
	for i, w := range wires {
		e, ok := files[w.File]
		if !ok {
			src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(w.File)))
			if err != nil {
				if src, ok = pending[w.File]; !ok || !pretend {
					return err
				}
			}
			e = &edit{content: src}
			files[w.File] = e
			order = append(order, w.File)
		}
		insert := markers.Insert
		if w.Sorted {
			insert = markers.InsertSorted
		}
		out, changed, err := insert(e.content, w.File, w.Marker, w.Line)
		if err != nil {
			return err
		}
		if changed && w.Import != "" {
			if out, _, err = markers.AddImport(out, w.Import); err != nil {
				return fmt.Errorf("%s: %w", w.File, err)
			}
		}
		e.content, e.changed = out, e.changed || changed
		ops[i] = scaffold.OpIdentical
		if changed {
			ops[i] = "insert"
		}
	}
	for i, w := range wires {
		// A statement over several lines is reported by its first.
		line, _, _ := strings.Cut(w.Line, "\n")
		report(scaffold.Action{Op: ops[i], Path: w.File + ": " + line})
	}
	if pretend {
		return nil
	}
	for _, file := range order {
		e := files[file]
		if !e.changed {
			continue
		}
		out, err := markers.Format(e.content)
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(file)), out, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// unwire removes each line by its prefix and prunes imports the removal left
// unused.
func unwire(root string, wires []generate.Wire, pretend bool, report func(scaffold.Action)) error {
	wires = resolveRootServerWires(root, wires)
	for _, w := range wires {
		path := filepath.Join(root, filepath.FromSlash(w.File))
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out, changed := markers.Remove(src, w.Line)
		if !changed {
			report(scaffold.Action{Op: scaffold.OpIdentical, Path: w.File + ": " + w.Line + " (absent)"})
			continue
		}
		out = markers.PruneImports(out)
		if out, err = markers.Format(out); err != nil {
			return fmt.Errorf("%s: %w", w.File, err)
		}
		report(scaffold.Action{Op: "remove", Path: w.File + ": " + w.Line})
		if pretend {
			continue
		}
		if err := os.WriteFile(path, out, 0o644); err != nil {
			return err
		}
	}
	return nil
}
