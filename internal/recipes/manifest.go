// Package recipes installs, updates and removes declarative Bogie recipes:
// a bogie-recipe.yaml manifest plus text/template files, wired into a
// generated app with fenced inserts. A recipe never runs a shell hook;
// Bogie itself writes every file, so --pretend, remove and update stay
// reliable (docs/DESIGN.md, issue #71).
package recipes

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

const manifestName = "bogie-recipe.yaml"

var recipeName = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// Manifest is bogie-recipe.yaml, schema 1.
type Manifest struct {
	Schema      int         `yaml:"schema"`
	Name        string      `yaml:"name"`
	Description string      `yaml:"description"`
	Bogie       string      `yaml:"bogie"`
	Vars        []Var       `yaml:"-"`
	Packages    []string    `yaml:"packages"`
	Files       []File      `yaml:"files"`
	Inserts     []Insert    `yaml:"inserts"`
	Migrations  []Migration `yaml:"-"`
	Notes       string      `yaml:"notes"`
}

// Var is one install-time flag, set with --var name=value.
type Var struct {
	Name        string `yaml:"name"`
	Default     string `yaml:"default"`
	Description string `yaml:"description"`
	Required    bool   `yaml:"required"`
}

// File is one template copied into the app.
type File struct {
	Src  string `yaml:"src"`
	Dest string `yaml:"dest"`
}

// Insert is fenced Go placed above a wiring slot.
type Insert struct {
	File    string   `yaml:"file"`
	Slot    string   `yaml:"slot"`
	Imports []string `yaml:"imports"`
	Code    string   `yaml:"code"`
}

// Migration is one SQL file copied into db/migrate.
type Migration struct {
	Src  string `yaml:"src"`
	Dest string `yaml:"dest"`
}

type rawManifest struct {
	Schema      int       `yaml:"schema"`
	Name        string    `yaml:"name"`
	Description string    `yaml:"description"`
	Bogie       string    `yaml:"bogie"`
	Vars        yaml.Node `yaml:"vars"`
	Packages    []string  `yaml:"packages"`
	Files       []File    `yaml:"files"`
	Inserts     []Insert  `yaml:"inserts"`
	Migrations  yaml.Node `yaml:"migrations"`
	Notes       string    `yaml:"notes"`
	Hooks       yaml.Node `yaml:"hooks"`
	Install     yaml.Node `yaml:"install"`
}

// ParseManifest reads and checks bogie-recipe.yaml in dir.
func ParseManifest(dir string) (Manifest, error) {
	path := filepath.Join(dir, manifestName)
	b, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, fmt.Errorf("%s: %w", manifestName, err)
	}
	m, err := ParseManifestBytes(b)
	if err != nil {
		return Manifest{}, err
	}
	if err := CheckRecipeTree(dir, m); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// ParseManifestBytes parses a manifest. Unknown keys fail, and so do
// hooks or install scripts: v1 is declarative only.
func ParseManifestBytes(b []byte) (Manifest, error) {
	var raw rawManifest
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	dec.KnownFields(true)
	if err := dec.Decode(&raw); err != nil {
		return Manifest{}, fmt.Errorf("%s: %w", manifestName, err)
	}
	if raw.Hooks.Kind != 0 {
		return Manifest{}, fmt.Errorf("%s: hooks are not supported in schema 1; a recipe is files, inserts and packages only", manifestName)
	}
	if raw.Install.Kind != 0 {
		return Manifest{}, fmt.Errorf("%s: install scripts are not supported in schema 1", manifestName)
	}
	m := Manifest{
		Schema:      raw.Schema,
		Name:        raw.Name,
		Description: raw.Description,
		Bogie:       raw.Bogie,
		Packages:    raw.Packages,
		Files:       raw.Files,
		Inserts:     raw.Inserts,
		Notes:       raw.Notes,
	}
	vars, err := parseVars(raw.Vars)
	if err != nil {
		return Manifest{}, err
	}
	m.Vars = vars
	migs, err := parseMigrations(raw.Migrations)
	if err != nil {
		return Manifest{}, err
	}
	m.Migrations = migs
	if err := m.validate(); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

func (m Manifest) validate() error {
	if m.Schema != 1 {
		return fmt.Errorf("%s: schema %d is not supported; this Bogie reads schema 1", manifestName, m.Schema)
	}
	if !recipeName.MatchString(m.Name) {
		return fmt.Errorf("%s: name %q is not a recipe name (lowercase letters, digits, _ and -, starting with a letter)", manifestName, m.Name)
	}
	for i, f := range m.Files {
		if f.Src == "" || f.Dest == "" {
			return fmt.Errorf("%s: files[%d] needs src and dest", manifestName, i)
		}
		if err := safeRel(f.Src); err != nil {
			return fmt.Errorf("%s: files[%d] src: %w", manifestName, i, err)
		}
		if err := safeRel(f.Dest); err != nil {
			return fmt.Errorf("%s: files[%d] dest: %w", manifestName, i, err)
		}
		if err := reservedDest(f.Dest); err != nil {
			return fmt.Errorf("%s: files[%d] dest: %w", manifestName, i, err)
		}
	}
	for i, ins := range m.Inserts {
		if ins.File == "" || ins.Slot == "" || strings.TrimSpace(ins.Code) == "" {
			return fmt.Errorf("%s: inserts[%d] needs file, slot and code", manifestName, i)
		}
		if err := safeRel(ins.File); err != nil {
			return fmt.Errorf("%s: inserts[%d] file: %w", manifestName, i, err)
		}
		if err := reservedDest(ins.File); err != nil {
			return fmt.Errorf("%s: inserts[%d] file: %w", manifestName, i, err)
		}
	}
	for i, mig := range m.Migrations {
		if mig.Src == "" {
			return fmt.Errorf("%s: migrations[%d] needs src", manifestName, i)
		}
		if err := safeRel(mig.Src); err != nil {
			return fmt.Errorf("%s: migrations[%d] src: %w", manifestName, i, err)
		}
		dest := mig.Dest
		if dest == "" {
			dest = "db/migrate/" + filepath.Base(mig.Src)
		}
		if mig.Dest != "" {
			if err := safeRel(mig.Dest); err != nil {
				return fmt.Errorf("%s: migrations[%d] dest: %w", manifestName, i, err)
			}
		}
		if err := reservedDest(dest); err != nil {
			return fmt.Errorf("%s: migrations[%d] dest: %w", manifestName, i, err)
		}
	}
	for i, p := range m.Packages {
		if strings.TrimSpace(p) == "" {
			return fmt.Errorf("%s: packages[%d] is empty", manifestName, i)
		}
	}
	return nil
}

func parseVars(n yaml.Node) ([]Var, error) {
	if n.Kind == 0 {
		return nil, nil
	}
	switch n.Kind {
	case yaml.SequenceNode:
		var vars []Var
		if err := n.Decode(&vars); err != nil {
			return nil, fmt.Errorf("%s: vars: %w", manifestName, err)
		}
		for i, v := range vars {
			if v.Name == "" {
				return nil, fmt.Errorf("%s: vars[%d] needs a name", manifestName, i)
			}
		}
		return vars, nil
	case yaml.MappingNode:
		var out []Var
		for i := 0; i < len(n.Content); i += 2 {
			name := n.Content[i].Value
			val := n.Content[i+1]
			v := Var{Name: name}
			switch val.Kind {
			case yaml.ScalarNode:
				v.Default = val.Value
			case yaml.MappingNode:
				if err := val.Decode(&v); err != nil {
					return nil, fmt.Errorf("%s: vars.%s: %w", manifestName, name, err)
				}
				if v.Name == "" {
					v.Name = name
				}
			default:
				return nil, fmt.Errorf("%s: vars.%s: want a default or a mapping", manifestName, name)
			}
			out = append(out, v)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("%s: vars must be a list or a mapping", manifestName)
	}
}

func parseMigrations(n yaml.Node) ([]Migration, error) {
	if n.Kind == 0 {
		return nil, nil
	}
	if n.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("%s: migrations must be a list", manifestName)
	}
	var out []Migration
	for i, item := range n.Content {
		switch item.Kind {
		case yaml.ScalarNode:
			out = append(out, Migration{Src: item.Value})
		case yaml.MappingNode:
			var m Migration
			if err := item.Decode(&m); err != nil {
				return nil, fmt.Errorf("%s: migrations[%d]: %w", manifestName, i, err)
			}
			out = append(out, m)
		default:
			return nil, fmt.Errorf("%s: migrations[%d]: want a path or a mapping", manifestName, i)
		}
	}
	return out, nil
}

func safeRel(p string) error {
	if p == "" {
		return fmt.Errorf("empty path")
	}
	if filepath.IsAbs(p) || strings.HasPrefix(p, "/") {
		return fmt.Errorf("%q is absolute", p)
	}
	clean := filepath.ToSlash(filepath.Clean(p))
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("%q leaves the recipe", p)
	}
	return nil
}

// reservedDest reports a path a recipe must never write, even with --force.
func reservedDest(p string) error {
	clean := filepath.ToSlash(filepath.Clean(p))
	switch clean {
	case "bogie.toml", "go.mod", "go.sum", StateFile, ".git":
		return fmt.Errorf("%q is reserved", p)
	}
	if clean == ".git" || strings.HasPrefix(clean, ".git/") {
		return fmt.Errorf("%q is reserved", p)
	}
	return nil
}

// confinedFile resolves rel inside root and refuses a symlink that leaves
// the recipe directory.
func confinedFile(root, rel string) (string, error) {
	if err := safeRel(rel); err != nil {
		return "", err
	}
	joined := filepath.Join(root, filepath.FromSlash(rel))
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(joined)
	if err != nil {
		return "", err
	}
	relToRoot, err := filepath.Rel(resolvedRoot, resolved)
	if err != nil {
		return "", err
	}
	relToRoot = filepath.ToSlash(relToRoot)
	if relToRoot == ".." || strings.HasPrefix(relToRoot, "../") {
		return "", fmt.Errorf("%q resolves outside the recipe", rel)
	}
	return resolved, nil
}

// CheckRecipeTree verifies every src path stays inside dir after symlink
// resolution.
func CheckRecipeTree(dir string, m Manifest) error {
	for _, f := range m.Files {
		if _, err := confinedFile(dir, f.Src); err != nil {
			return fmt.Errorf("recipe file %s: %w", f.Src, err)
		}
	}
	for _, mig := range m.Migrations {
		if _, err := confinedFile(dir, mig.Src); err != nil {
			return fmt.Errorf("recipe migration %s: %w", mig.Src, err)
		}
	}
	return nil
}

// SlotMarker is the comment a slot names: "bogie:boot" and "boot" both
// mean "// bogie:boot".
func SlotMarker(slot string) string {
	slot = strings.TrimSpace(slot)
	slot = strings.TrimPrefix(slot, "//")
	slot = strings.TrimSpace(slot)
	slot = strings.TrimPrefix(slot, "bogie:")
	return "bogie:" + slot
}

// PackageModule is the module path of a packages: entry, without @version.
func PackageModule(pkg string) string {
	mod, _, _ := strings.Cut(pkg, "@")
	return strings.TrimSpace(mod)
}

// PackageVersion is the version of a packages: entry, or "".
func PackageVersion(pkg string) string {
	_, ver, ok := strings.Cut(pkg, "@")
	if !ok {
		return ""
	}
	return strings.TrimSpace(ver)
}
