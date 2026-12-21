package recipes

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// StateFile is the committed record of installed recipes, beside bogie.toml.
const StateFile = "bogie.recipes.yaml"

// State is bogie.recipes.yaml.
type State struct {
	Recipes []Installed `yaml:"recipes"`
}

// Installed is one recipe as add recorded it.
type Installed struct {
	Name       string            `yaml:"name"`
	Source     string            `yaml:"source"`
	Ref        string            `yaml:"ref"`
	Packages   []string          `yaml:"packages,omitempty"`
	Files      []InstalledFile   `yaml:"files,omitempty"`
	Inserts    []InstalledInsert `yaml:"inserts,omitempty"`
	Patches    []InstalledPatch  `yaml:"patches,omitempty"`
	Migrations []string          `yaml:"migrations,omitempty"`
	Replace    []string          `yaml:"replace,omitempty"`
	Vars       map[string]string `yaml:"vars,omitempty"`
}

// InstalledFile is one written file and the hash add recorded.
type InstalledFile struct {
	Path   string `yaml:"path"`
	SHA256 string `yaml:"sha256"`
}

// InstalledInsert is one fenced block and the hash of its body.
type InstalledInsert struct {
	File   string `yaml:"file"`
	Slot   string `yaml:"slot"`
	SHA256 string `yaml:"sha256"`
}

// InstalledPatch is one 3-way patch as add recorded it. The rendered
// unified diff and the Base it applied to are kept so update and remove
// can reconstruct Theirs without the recipe tree that was installed.
type InstalledPatch struct {
	File         string `yaml:"file"`
	Src          string `yaml:"src"`
	PatchSHA256  string `yaml:"patch_sha256"`
	BaseSHA256   string `yaml:"base_sha256"`
	TheirsSHA256 string `yaml:"theirs_sha256"`
	Patch        string `yaml:"patch"`
	Base         string `yaml:"base"`
}

// LoadState reads bogie.recipes.yaml. A missing file is an empty state.
func LoadState(root string) (State, error) {
	b, err := os.ReadFile(filepath.Join(root, StateFile))
	if err != nil {
		if os.IsNotExist(err) {
			return State{}, nil
		}
		return State{}, err
	}
	var s State
	if err := yaml.Unmarshal(b, &s); err != nil {
		return State{}, fmt.Errorf("%s: %w", StateFile, err)
	}
	return s, nil
}

// SaveState writes bogie.recipes.yaml. An empty state removes the file.
func SaveState(root string, s State) error {
	path := filepath.Join(root, StateFile)
	if len(s.Recipes) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	b, err := yaml.Marshal(s)
	if err != nil {
		return err
	}
	header := []byte("# Installed Bogie recipes. Written by `bogie recipe`; commit this file.\n")
	return os.WriteFile(path, append(header, b...), 0o644)
}

// Find returns the installed recipe named name.
func (s State) Find(name string) (Installed, int, bool) {
	for i, r := range s.Recipes {
		if r.Name == name {
			return r, i, true
		}
	}
	return Installed{}, -1, false
}
