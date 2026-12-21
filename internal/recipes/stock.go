package recipes

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/bogie-go/bogie/internal/scaffold"
	"github.com/bogie-go/bogie/templates"
)

// renderStock returns this Bogie's template output for file, matching
// bogie.toml options. ok is false when file is not a stock template, or
// when the template renders to nothing (a --jobs file on a plain app).
func renderStock(file string, vars scaffold.Vars) ([]byte, bool, error) {
	want := filepath.ToSlash(file)
	var found string
	err := fs.WalkDir(templates.App, "app", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(p, "app/")
		if scaffold.OutputPath(rel) == want {
			found = p
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	if found == "" {
		return nil, false, nil
	}
	content, err := renderAppTemplate(found, vars)
	if err != nil {
		return nil, false, err
	}
	if len(bytes.TrimSpace(content)) == 0 {
		return nil, false, nil
	}
	return content, true, nil
}

func renderAppTemplate(p string, vars scaffold.Vars) ([]byte, error) {
	b, err := fs.ReadFile(templates.App, p)
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(p, ".tmpl") {
		return b, nil
	}
	t, err := template.New(path.Base(p)).Parse(string(b))
	if err != nil {
		return nil, fmt.Errorf("stock template %s: %w", p, err)
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, vars); err != nil {
		return nil, fmt.Errorf("stock template %s: %w", p, err)
	}
	return buf.Bytes(), nil
}

// patchBase is the 3-way merge Base for file: the stock template when
// Bogie generated it, otherwise the current file on disk.
func patchBase(root, file string, vars scaffold.Vars) (base []byte, stock bool, err error) {
	stockBytes, ok, err := renderStock(file, vars)
	if err != nil {
		return nil, false, err
	}
	if ok {
		return stockBytes, true, nil
	}
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
	if err != nil {
		return nil, false, err
	}
	return b, false, nil
}
