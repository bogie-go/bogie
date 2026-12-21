package recipes

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/bogie-go/bogie/internal/markers"
	"github.com/bogie-go/bogie/internal/scaffold"
)

// Options is what the CLI passes the engine.
type Options struct {
	Root    string
	Out     io.Writer
	Pretend bool
	Force   bool
	Vars    map[string]string
	Bogie   string
	App     scaffold.Vars
}

func (o Options) say(format string, a ...any) {
	_, _ = fmt.Fprintf(o.Out, format, a...)
}

// Info prints a recipe's manifest without installing it.
func Info(spec string, out io.Writer) error {
	r, err := Resolve(spec)
	if err != nil {
		return err
	}
	defer r.Close()
	m := r.Manifest
	say := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format, a...) }
	say("%s  %s\n", m.Name, m.Description)
	say("  source  %s\n", r.Spec.Source)
	say("  ref     %s\n", r.Ref)
	if m.Bogie != "" {
		say("  bogie   %s\n", m.Bogie)
	}
	if len(m.Packages) > 0 {
		say("  packages\n")
		for _, p := range m.Packages {
			say("    %s\n", p)
		}
	}
	if len(m.Vars) > 0 {
		say("  vars\n")
		for _, v := range m.Vars {
			say("    %s", v.Name)
			if v.Default != "" {
				say("=%s", v.Default)
			}
			if v.Description != "" {
				say("  %s", v.Description)
			}
			say("\n")
		}
	}
	if len(m.Files) > 0 {
		say("  files\n")
		for _, f := range m.Files {
			say("    %s -> %s\n", f.Src, f.Dest)
		}
	}
	if len(m.Inserts) > 0 {
		say("  inserts\n")
		for _, ins := range m.Inserts {
			say("    %s above // %s\n", ins.File, SlotMarker(ins.Slot))
		}
	}
	if len(m.Patches) > 0 {
		say("  patches\n")
		for _, p := range m.Patches {
			say("    %s <- %s\n", p.File, p.Src)
		}
	}
	if len(m.Migrations) > 0 {
		say("  migrations\n")
		for _, mig := range m.Migrations {
			say("    %s\n", mig.Src)
		}
	}
	if strings.TrimSpace(m.Notes) != "" {
		say("  notes\n")
		for _, line := range strings.Split(strings.TrimRight(m.Notes, "\n"), "\n") {
			say("    %s\n", line)
		}
	}
	return nil
}

// List prints installed recipes from bogie.recipes.yaml.
func List(root string, out io.Writer) error {
	s, err := LoadState(root)
	if err != nil {
		return err
	}
	if len(s.Recipes) == 0 {
		_, _ = fmt.Fprintln(out, "no recipes installed")
		return nil
	}
	for _, r := range s.Recipes {
		_, _ = fmt.Fprintf(out, "%s  %s  %s\n", r.Name, r.Source, r.Ref)
	}
	return nil
}

// Add installs a recipe into the app at opts.Root.
func Add(spec string, opts Options) error {
	r, err := Resolve(spec)
	if err != nil {
		return err
	}
	defer r.Close()
	if err := CheckBogie(r.Manifest.Bogie, opts.Bogie); err != nil {
		return err
	}
	state, err := LoadState(opts.Root)
	if err != nil {
		return err
	}
	if _, _, ok := state.Find(r.Manifest.Name); ok {
		return fmt.Errorf("recipe %s is already installed; bogie recipe update %s", r.Manifest.Name, r.Manifest.Name)
	}
	vars, err := resolveVars(r.Manifest, opts.Vars)
	if err != nil {
		return err
	}
	plan, err := buildPlan(opts.Root, r, vars, opts.App)
	if err != nil {
		return err
	}
	if err := checkSlots(opts.Root, r.Manifest); err != nil {
		return err
	}
	patches, err := planPatches(opts, r, vars, nil)
	if err != nil {
		return err
	}
	plan.patches = patches
	if _, err := applyPackages(opts.Root, r.Dir, r.Manifest.Packages, r.Local, opts.Out, opts.Pretend, opts.say); err != nil {
		return err
	}
	if err := writePlan(opts, plan, false); err != nil {
		return err
	}
	if err := tidy(opts.Root, opts.Out, opts.Pretend, opts.say); err != nil {
		return err
	}
	if strings.TrimSpace(r.Manifest.Notes) != "" {
		opts.say("\n%s\n", strings.TrimRight(r.Manifest.Notes, "\n"))
	}
	return nil
}

// Remove uninstalls a recipe. Modified files stay unless Force; migrations
// stay either way.
func Remove(name string, opts Options) error {
	state, err := LoadState(opts.Root)
	if err != nil {
		return err
	}
	inst, idx, ok := state.Find(name)
	if !ok {
		return fmt.Errorf("recipe %s is not installed", name)
	}
	files := map[string][]string{}
	for _, ins := range inst.Inserts {
		files[ins.File] = append(files[ins.File], ins.Slot)
	}
	for file := range files {
		path := filepath.Join(opts.Root, filepath.FromSlash(file))
		src, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				opts.say("%12s  %s (already gone)\n", "skip", file)
				continue
			}
			return err
		}
		next, changed := RemoveFences(src, name)
		if !changed {
			opts.say("%12s  %s (no fenced block)\n", "skip", file)
			continue
		}
		opts.say("%12s  %s\n", "remove", file)
		if opts.Pretend {
			continue
		}
		formatted, err := pruneGo(opts.Root, file, next)
		if err != nil {
			return err
		}
		if err := os.WriteFile(path, formatted, 0o644); err != nil {
			return err
		}
	}
	if err := reversePatchesOnRemove(opts, inst); err != nil {
		return err
	}
	for _, f := range inst.Files {
		path := filepath.Join(opts.Root, filepath.FromSlash(f.Path))
		b, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				opts.say("%12s  %s (already gone)\n", "skip", f.Path)
				continue
			}
			return err
		}
		if Hash(b) != f.SHA256 && !opts.Force {
			opts.say("%12s  %s was edited; left in place (bogie recipe remove --force deletes it)\n", "keep", f.Path)
			continue
		}
		opts.say("%12s  %s\n", "remove", f.Path)
		if opts.Pretend {
			continue
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	if len(inst.Migrations) > 0 {
		opts.say("%12s  migrations stay in db/migrate; roll them back yourself if the tables should go\n", "note")
		for _, m := range inst.Migrations {
			opts.say("%12s  %s\n", "keep", m)
		}
	}
	// Tidy while a local replace is still in place, so an untagged module
	// is not looked up on the proxy; then drop the replace and tidy again.
	if err := tidy(opts.Root, opts.Out, opts.Pretend, opts.say); err != nil {
		return err
	}
	if err := dropReplaces(opts.Root, inst.Replace, opts.Out, opts.Pretend, opts.say); err != nil {
		return err
	}
	if len(inst.Replace) > 0 {
		if err := tidy(opts.Root, opts.Out, opts.Pretend, opts.say); err != nil {
			return err
		}
	}
	if opts.Pretend {
		return nil
	}
	state.Recipes = append(state.Recipes[:idx], state.Recipes[idx+1:]...)
	return SaveState(opts.Root, state)
}

// Update moves an installed recipe to spec's ref (or the latest).
func Update(spec string, opts Options) error {
	state, err := LoadState(opts.Root)
	if err != nil {
		return err
	}
	parsed, err := ParseSpec(spec)
	if err != nil {
		return err
	}
	name := parsed.Source
	inst, idx, ok := state.Find(name)
	if !ok {
		// The argument may be the original source rather than the name.
		for i, r := range state.Recipes {
			if r.Source == parsed.Source || r.Name == parsed.Source {
				inst, idx, ok = r, i, true
				break
			}
		}
	}
	if !ok {
		return fmt.Errorf("recipe %s is not installed", parsed.Source)
	}
	fetch := inst.Source
	if parsed.Ref != "" {
		fetch = inst.Source + "@" + parsed.Ref
	} else if parsed.Source != inst.Name && parsed.Source != inst.Source {
		fetch = spec
	}
	r, err := Resolve(fetch)
	if err != nil {
		return err
	}
	defer r.Close()
	if r.Manifest.Name != inst.Name {
		return fmt.Errorf("recipe %s resolved to %s; names must stay the same", inst.Name, r.Manifest.Name)
	}
	if err := CheckBogie(r.Manifest.Bogie, opts.Bogie); err != nil {
		return err
	}
	vars, err := resolveVars(r.Manifest, mergeVars(inst.Vars, opts.Vars))
	if err != nil {
		return err
	}
	if err := checkSlots(opts.Root, r.Manifest); err != nil {
		return err
	}

	if err := dropReplaces(opts.Root, inst.Replace, opts.Out, opts.Pretend, opts.say); err != nil {
		return err
	}
	replaces, err := applyPackages(opts.Root, r.Dir, r.Manifest.Packages, r.Local, opts.Out, opts.Pretend, opts.say)
	if err != nil {
		return err
	}

	oldFiles, oldInserts, _ := renderOld(opts, inst)

	if err := updateInserts(opts, inst, r.Manifest, oldInserts); err != nil {
		return err
	}

	plan, err := buildPlan(opts.Root, r, vars, opts.App)
	if err != nil {
		return err
	}
	nextPatches, err := planPatches(opts, r, vars, inst.Patches)
	if err != nil {
		return err
	}
	plan.patches = nextPatches
	recordedPatches, patchConflicts, err := applyPatchesOnUpdate(opts, inst, nextPatches)
	if err != nil {
		return err
	}
	recordedFiles := map[string]InstalledFile{}
	for _, f := range inst.Files {
		recordedFiles[f.Path] = f
	}
	for _, f := range plan.files {
		path := filepath.Join(opts.Root, filepath.FromSlash(f.dest))
		ours, err := os.ReadFile(path)
		switch {
		case os.IsNotExist(err):
			opts.say("%12s  %s\n", "create", f.dest)
			if !opts.Pretend {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					return err
				}
				if err := os.WriteFile(path, f.content, 0o644); err != nil {
					return err
				}
			}
		case err != nil:
			return err
		case bytes.Equal(ours, f.content):
			opts.say("%12s  %s\n", "identical", f.dest)
		default:
			rec, known := recordedFiles[f.dest]
			if known && Hash(ours) == rec.SHA256 {
				opts.say("%12s  %s\n", "update", f.dest)
				if !opts.Pretend {
					if err := os.WriteFile(path, f.content, 0o644); err != nil {
						return err
					}
				}
				continue
			}
			base := oldFiles[f.dest]
			merged, conflict, err := mergeText(ours, base, f.content)
			if err != nil {
				return err
			}
			if conflict {
				opts.say("%12s  %s\n", "conflict", f.dest)
			} else {
				opts.say("%12s  %s\n", "merged", f.dest)
			}
			if !opts.Pretend {
				if err := os.WriteFile(path, merged, 0o644); err != nil {
					return err
				}
			}
		}
	}
	for dest := range recordedFiles {
		still := false
		for _, f := range plan.files {
			if f.dest == dest {
				still = true
				break
			}
		}
		if still {
			continue
		}
		path := filepath.Join(opts.Root, filepath.FromSlash(dest))
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if Hash(b) != recordedFiles[dest].SHA256 && !opts.Force {
			opts.say("%12s  %s was edited; left in place\n", "keep", dest)
			continue
		}
		opts.say("%12s  %s\n", "remove", dest)
		if !opts.Pretend {
			_ = os.Remove(path)
		}
	}

	haveMig := map[string]bool{}
	for _, m := range inst.Migrations {
		haveMig[m] = true
	}
	var migrations []string
	migrations = append(migrations, inst.Migrations...)
	for _, m := range plan.migrations {
		if haveMig[m.dest] {
			continue
		}
		opts.say("%12s  %s\n", "create", m.dest)
		if !opts.Pretend {
			path := filepath.Join(opts.Root, filepath.FromSlash(m.dest))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(path, m.content, 0o644); err != nil {
				return err
			}
		}
		migrations = append(migrations, m.dest)
	}

	if err := tidy(opts.Root, opts.Out, opts.Pretend, opts.say); err != nil {
		return err
	}
	if opts.Pretend {
		return patchConflictError(patchConflicts)
	}
	installed, err := snapshot(opts.Root, r, vars, replaces, plan)
	if err != nil {
		return err
	}
	installed.Migrations = migrations
	installed.Patches = recordedPatches
	state.Recipes[idx] = installed
	if err := SaveState(opts.Root, state); err != nil {
		return err
	}
	return patchConflictError(patchConflicts)
}

type plannedFile struct {
	dest    string
	content []byte
}

type plannedMig struct {
	dest    string
	content []byte
}

type plan struct {
	files      []plannedFile
	inserts    []Insert
	patches    []plannedPatch
	migrations []plannedMig
	vars       map[string]string
	recipe     *Resolved
}

func buildPlan(root string, r *Resolved, vars map[string]string, app scaffold.Vars) (plan, error) {
	p := plan{inserts: r.Manifest.Inserts, vars: vars, recipe: r}
	data := templateData(app, r.Manifest.Name, vars)
	for _, f := range r.Manifest.Files {
		src := filepath.Join(r.Dir, filepath.FromSlash(f.Src))
		b, err := os.ReadFile(src)
		if err != nil {
			return plan{}, fmt.Errorf("recipe file %s: %w", f.Src, err)
		}
		rendered, err := renderTemplate(f.Src, b, data)
		if err != nil {
			return plan{}, err
		}
		if strings.HasSuffix(f.Dest, ".go") {
			formatted, err := processGo(root, f.Dest, rendered)
			if err != nil {
				return plan{}, err
			}
			rendered = formatted
		}
		p.files = append(p.files, plannedFile{dest: f.Dest, content: rendered})
	}
	for _, mig := range r.Manifest.Migrations {
		src := filepath.Join(r.Dir, filepath.FromSlash(mig.Src))
		b, err := os.ReadFile(src)
		if err != nil {
			return plan{}, fmt.Errorf("recipe migration %s: %w", mig.Src, err)
		}
		dest := mig.Dest
		if dest == "" {
			dest = "db/migrate/" + filepath.Base(mig.Src)
		}
		p.migrations = append(p.migrations, plannedMig{dest: dest, content: b})
	}
	_ = root
	return p, nil
}

func writePlan(opts Options, p plan, updating bool) error {
	_ = updating
	r := p.recipe
	for _, f := range p.files {
		path := filepath.Join(opts.Root, filepath.FromSlash(f.dest))
		existing, err := os.ReadFile(path)
		switch {
		case os.IsNotExist(err):
			opts.say("%12s  %s\n", "create", f.dest)
		case err != nil:
			return err
		case bytes.Equal(existing, f.content):
			opts.say("%12s  %s\n", "identical", f.dest)
			continue
		case opts.Force:
			opts.say("%12s  %s\n", "force", f.dest)
		default:
			return fmt.Errorf("%s already exists and differs; --force overwrites it", f.dest)
		}
		if opts.Pretend {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, f.content, 0o644); err != nil {
			return err
		}
	}
	for _, ins := range p.inserts {
		path := filepath.Join(opts.Root, filepath.FromSlash(ins.File))
		src, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("%s: %w", ins.File, err)
		}
		next, changed, err := InsertFence(src, ins.File, r.Manifest.Name, ins.Slot, ins.Code)
		if err != nil {
			return err
		}
		formatted, err := formatGo(opts.Root, ins.File, next, ins.Imports)
		if err != nil {
			return err
		}
		if !changed && bytes.Equal(formatted, src) {
			opts.say("%12s  %s above // %s\n", "identical", ins.File, SlotMarker(ins.Slot))
			continue
		}
		opts.say("%12s  %s above // %s\n", "insert", ins.File, SlotMarker(ins.Slot))
		if opts.Pretend {
			continue
		}
		if err := os.WriteFile(path, formatted, 0o644); err != nil {
			return err
		}
	}
	patchConflicts, err := applyPatchesOnAdd(opts, p.patches)
	if err != nil {
		return err
	}
	for _, m := range p.migrations {
		path := filepath.Join(opts.Root, filepath.FromSlash(m.dest))
		existing, err := os.ReadFile(path)
		switch {
		case os.IsNotExist(err):
			opts.say("%12s  %s\n", "create", m.dest)
		case err != nil:
			return err
		case bytes.Equal(existing, m.content):
			opts.say("%12s  %s\n", "identical", m.dest)
			continue
		default:
			return fmt.Errorf("%s already exists and differs", m.dest)
		}
		if opts.Pretend {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, m.content, 0o644); err != nil {
			return err
		}
	}
	if opts.Pretend {
		opts.say("%12s  %s\n", "would", StateFile)
		return patchConflictError(patchConflicts)
	}
	if patchConflicts > 0 {
		opts.say("\n%d file(s) have conflict markers; resolve them, then run bogie recipe add again after the tree is clean, or edit the markers by hand.\n", patchConflicts)
		return patchConflictError(patchConflicts)
	}
	replaces := localReplaces(r.Dir, r.Manifest.Packages)
	if !r.Local {
		replaces = nil
	}
	installed, err := snapshot(opts.Root, r, p.vars, replaces, p)
	if err != nil {
		return err
	}
	state, err := LoadState(opts.Root)
	if err != nil {
		return err
	}
	state.Recipes = append(state.Recipes, installed)
	opts.say("%12s  %s\n", "write", StateFile)
	return SaveState(opts.Root, state)
}

func snapshot(root string, r *Resolved, vars map[string]string, replaces []string, p plan) (Installed, error) {
	inst := Installed{
		Name:     r.Manifest.Name,
		Source:   r.Spec.Source,
		Ref:      r.Ref,
		Packages: append([]string(nil), r.Manifest.Packages...),
		Replace:  replaces,
		Vars:     vars,
	}
	for _, f := range p.files {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f.dest)))
		if err != nil {
			b = f.content
		}
		inst.Files = append(inst.Files, InstalledFile{Path: f.dest, SHA256: Hash(b)})
	}
	insertsByFile := map[string]int{}
	for _, ins := range r.Manifest.Inserts {
		src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(ins.File)))
		if err != nil {
			return Installed{}, err
		}
		bodies := FenceBodies(src, r.Manifest.Name)
		i := insertsByFile[ins.File]
		insertsByFile[ins.File] = i + 1
		sum := Hash([]byte(fenceBody(ins.Code, "")))
		if i < len(bodies) {
			sum = Hash([]byte(strings.TrimSpace(bodies[i])))
		}
		inst.Inserts = append(inst.Inserts, InstalledInsert{File: ins.File, Slot: SlotMarker(ins.Slot), SHA256: sum})
	}
	for _, ptc := range p.patches {
		inst.Patches = append(inst.Patches, ptc.recorded())
	}
	for _, m := range p.migrations {
		inst.Migrations = append(inst.Migrations, m.dest)
	}
	return inst, nil
}

func checkSlots(root string, m Manifest) error {
	for _, ins := range m.Inserts {
		src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(ins.File)))
		if err != nil {
			return fmt.Errorf("%s: %w", ins.File, err)
		}
		marker := SlotMarker(ins.Slot)
		name := strings.TrimPrefix(marker, "bogie:")
		if err := markers.Check(src, ins.File, name); err != nil {
			return err
		}
	}
	return nil
}

func resolveVars(m Manifest, given map[string]string) (map[string]string, error) {
	out := map[string]string{}
	known := map[string]Var{}
	for _, v := range m.Vars {
		known[v.Name] = v
		if v.Default != "" {
			out[v.Name] = v.Default
		}
	}
	for k, val := range given {
		if _, ok := known[k]; !ok && len(m.Vars) > 0 {
			return nil, fmt.Errorf("recipe %s has no var %q", m.Name, k)
		}
		out[k] = val
	}
	for _, v := range m.Vars {
		if v.Required && out[v.Name] == "" {
			return nil, fmt.Errorf("recipe %s needs --var %s=VALUE", m.Name, v.Name)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func mergeVars(old, given map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range old {
		out[k] = v
	}
	for k, v := range given {
		out[k] = v
	}
	return out
}

type renderVars struct {
	scaffold.Vars
	Recipe string
	Var    map[string]string
}

func templateData(app scaffold.Vars, recipe string, vars map[string]string) renderVars {
	if vars == nil {
		vars = map[string]string{}
	}
	return renderVars{Vars: app, Recipe: recipe, Var: vars}
}

func renderTemplate(name string, src []byte, data renderVars) ([]byte, error) {
	if !strings.Contains(string(src), "{{") {
		return src, nil
	}
	t, err := template.New(filepath.Base(name)).Parse(string(src))
	if err != nil {
		return nil, fmt.Errorf("recipe template %s: %w", name, err)
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("recipe template %s: %w", name, err)
	}
	return buf.Bytes(), nil
}

func mergeText(ours, base, theirs []byte) ([]byte, bool, error) {
	return merge3(ours, base, theirs, "yours", "recipe old", "recipe new")
}

func renderOld(opts Options, inst Installed) (map[string][]byte, map[string][]Insert, error) {
	fetch := inst.Source
	if !isLocalSource(inst.Source) && inst.Ref != "" && inst.Ref != "local" {
		fetch = inst.Source + "@" + inst.Ref
	}
	r, err := Resolve(fetch)
	if err != nil {
		return map[string][]byte{}, map[string][]Insert{}, err
	}
	defer r.Close()
	plan, err := buildPlan(opts.Root, r, inst.Vars, opts.App)
	if err != nil {
		return map[string][]byte{}, map[string][]Insert{}, err
	}
	out := map[string][]byte{}
	for _, f := range plan.files {
		out[f.dest] = f.content
	}
	inserts := map[string][]Insert{}
	for _, ins := range r.Manifest.Inserts {
		inserts[ins.File] = append(inserts[ins.File], ins)
	}
	return out, inserts, nil
}

func isLocalSource(source string) bool {
	_, ok := localDir(source)
	return ok
}

// updateInserts replaces unmodified fenced blocks with the new recipe's
// code, three-way merges an edited block, drops leftover fences, and
// inserts any new slots.
func updateInserts(opts Options, inst Installed, man Manifest, oldInserts map[string][]Insert) error {
	recorded := map[string][]InstalledInsert{}
	for _, ins := range inst.Inserts {
		recorded[ins.File] = append(recorded[ins.File], ins)
	}
	wanted := map[string][]Insert{}
	for _, ins := range man.Inserts {
		wanted[ins.File] = append(wanted[ins.File], ins)
	}
	seen := map[string]bool{}
	for file := range recorded {
		seen[file] = true
	}
	for file := range wanted {
		seen[file] = true
	}
	for file := range seen {
		path := filepath.Join(opts.Root, filepath.FromSlash(file))
		src, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		next, err := rewriteFences(opts, inst.Name, file, src, recorded[file], oldInserts[file], wanted[file])
		if err != nil {
			return err
		}
		var imps []string
		for _, ins := range wanted[file] {
			imps = append(imps, ins.Imports...)
		}
		formatted, err := formatGo(opts.Root, file, next, imps)
		if err != nil {
			return err
		}
		if bytes.Equal(formatted, src) {
			opts.say("%12s  %s\n", "identical", file)
			continue
		}
		opts.say("%12s  %s\n", "update", file)
		if opts.Pretend {
			continue
		}
		if err := os.WriteFile(path, formatted, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func rewriteFences(opts Options, name, file string, src []byte, recorded []InstalledInsert, old, wanted []Insert) ([]byte, error) {
	bodies := FenceBodies(src, name)
	allClean := true
	for i, body := range bodies {
		if i >= len(recorded) || Hash([]byte(strings.TrimSpace(body))) != recorded[i].SHA256 {
			allClean = false
			break
		}
	}
	if (allClean || opts.Force) && len(bodies) > 0 {
		stripped, _ := RemoveFences(src, name)
		next := stripped
		for _, ins := range wanted {
			inserted, _, err := InsertFence(next, file, name, ins.Slot, ins.Code)
			if err != nil {
				return nil, err
			}
			next = inserted
		}
		return next, nil
	}
	next := src
	n := len(bodies)
	if len(wanted) < n {
		n = len(wanted)
	}
	for i := 0; i < n; i++ {
		body := FenceBodies(next, name)
		if i >= len(body) {
			break
		}
		unmodified := i < len(recorded) && Hash([]byte(strings.TrimSpace(body[i]))) == recorded[i].SHA256
		if unmodified || opts.Force {
			replaced, _, err := ReplaceFence(next, name, i, wanted[i].Code)
			if err != nil {
				return nil, err
			}
			next = replaced
			continue
		}
		base := ""
		if i < len(old) {
			base = fenceBody(old[i].Code, indentOf(body[i]))
		}
		merged, conflict, err := mergeText([]byte(body[i]), []byte(base), []byte(fenceBody(wanted[i].Code, indentOf(body[i]))))
		if err != nil {
			return nil, err
		}
		if conflict {
			opts.say("%12s  %s fence was edited; left as it is\n", "keep", file)
			continue
		}
		replaced, _, err := ReplaceFence(next, name, i, string(merged))
		if err != nil {
			return nil, err
		}
		next = replaced
	}
	have := len(FenceBodies(next, name))
	for i := have; i < len(wanted); i++ {
		inserted, _, err := InsertFence(next, file, name, wanted[i].Slot, wanted[i].Code)
		if err != nil {
			return nil, err
		}
		next = inserted
	}
	return next, nil
}

func indentOf(body string) string {
	for _, line := range strings.Split(body, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		return line[:len(line)-len(strings.TrimLeft(line, " \t"))]
	}
	return "\t"
}
