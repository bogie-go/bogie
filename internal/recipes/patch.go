package recipes

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// plannedPatch is one rendered patch, ready to merge.
type plannedPatch struct {
	file   string
	src    string
	patch  []byte
	base   []byte
	theirs []byte
}

func (p plannedPatch) recorded() InstalledPatch {
	return InstalledPatch{
		File:         p.file,
		Src:          p.src,
		PatchSHA256:  Hash(p.patch),
		BaseSHA256:   Hash(p.base),
		TheirsSHA256: Hash(p.theirs),
		Patch:        string(p.patch),
		Base:         string(p.base),
	}
}

func planPatches(opts Options, r *Resolved, vars map[string]string, recorded []InstalledPatch) ([]plannedPatch, error) {
	data := templateData(opts.App, r.Manifest.Name, vars)
	prev := map[string]InstalledPatch{}
	for _, p := range recorded {
		prev[p.File+"\x00"+p.Src] = p
	}
	var out []plannedPatch
	for _, spec := range r.Manifest.Patches {
		src := filepath.Join(r.Dir, filepath.FromSlash(spec.Src))
		raw, err := os.ReadFile(src)
		if err != nil {
			return nil, fmt.Errorf("recipe patch %s: %w", spec.Src, err)
		}
		rendered, err := renderTemplate(spec.Src, raw, data)
		if err != nil {
			return nil, err
		}
		if len(bytes.TrimSpace(rendered)) == 0 {
			return nil, fmt.Errorf("recipe patch %s is empty", spec.Src)
		}
		base, stock, err := patchBase(opts.Root, spec.File, opts.App)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, fmt.Errorf("%s: cannot patch a missing file", spec.File)
			}
			return nil, fmt.Errorf("%s: %w", spec.File, err)
		}
		// A later update of a non-stock file must apply against the Base
		// recorded at install, not the already-patched file on disk.
		if rec, ok := prev[spec.File+"\x00"+spec.Src]; ok && !stock && rec.Base != "" {
			base = []byte(rec.Base)
		}
		theirs, err := applyUnifiedDiff(base, spec.File, rendered)
		if err != nil {
			return nil, fmt.Errorf("%s: patch %s does not apply to the stock file: %w", spec.File, spec.Src, err)
		}
		if strings.HasSuffix(spec.File, ".go") {
			formatted, err := processGo(opts.Root, spec.File, theirs)
			if err != nil {
				return nil, err
			}
			theirs = formatted
		}
		out = append(out, plannedPatch{
			file: spec.File, src: spec.Src, patch: rendered,
			base: base, theirs: theirs,
		})
	}
	return out, nil
}

// applyPatchesOnAdd 3-way merges each patch into the app. A conflict is
// written with markers, the same way app:update does, and reported.
func applyPatchesOnAdd(opts Options, patches []plannedPatch) (int, error) {
	conflicts := 0
	for _, p := range patches {
		path := filepath.Join(opts.Root, filepath.FromSlash(p.file))
		ours, err := os.ReadFile(path)
		if err != nil {
			return conflicts, fmt.Errorf("%s: %w", p.file, err)
		}
		merged, conflict, err := merge3(ours, p.base, p.theirs, "yours", "bogie stock", "recipe patch")
		if err != nil {
			return conflicts, err
		}
		if !conflict && strings.HasSuffix(p.file, ".go") && !hasConflictMarkers(merged) {
			formatted, err := processGo(opts.Root, p.file, merged)
			if err != nil {
				return conflicts, err
			}
			merged = formatted
		}
		if bytes.Equal(merged, ours) && !conflict {
			opts.say("%12s  %s\n", "identical", p.file)
			continue
		}
		if conflict {
			conflicts++
			opts.say("%12s  %s\n", "conflict", p.file)
		} else if bytes.Equal(ours, p.base) {
			opts.say("%12s  %s\n", "patch", p.file)
		} else {
			opts.say("%12s  %s\n", "merged", p.file)
		}
		if opts.Pretend {
			continue
		}
		if err := os.WriteFile(path, merged, 0o644); err != nil {
			return conflicts, err
		}
	}
	return conflicts, nil
}

// applyPatchesOnUpdate re-merges recorded patches against the new recipe.
func applyPatchesOnUpdate(opts Options, inst Installed, next []plannedPatch) ([]InstalledPatch, int, error) {
	recorded := map[string]InstalledPatch{}
	for _, p := range inst.Patches {
		recorded[p.File+"\x00"+p.Src] = p
	}
	wanted := map[string]plannedPatch{}
	for _, p := range next {
		wanted[p.file+"\x00"+p.src] = p
	}

	var kept []InstalledPatch
	conflicts := 0

	// Reverse patches the new recipe no longer ships, last recorded first
	// so stacked patches on one file unwind in order.
	for i := len(inst.Patches) - 1; i >= 0; i-- {
		old := inst.Patches[i]
		if _, ok := wanted[old.File+"\x00"+old.Src]; ok {
			continue
		}
		n, err := reversePatch(opts, old, "update")
		if err != nil {
			return nil, conflicts, err
		}
		conflicts += n
	}

	for _, p := range next {
		old, had := recorded[p.file+"\x00"+p.src]
		if !had {
			n, err := applyPatchesOnAdd(opts, []plannedPatch{p})
			if err != nil {
				return nil, conflicts, err
			}
			conflicts += n
			kept = append(kept, p.recorded())
			continue
		}
		n, rec, err := remergePatch(opts, old, p)
		if err != nil {
			return nil, conflicts, err
		}
		conflicts += n
		kept = append(kept, rec)
	}
	return kept, conflicts, nil
}

func remergePatch(opts Options, old InstalledPatch, next plannedPatch) (int, InstalledPatch, error) {
	oldTheirs, err := reconstructTheirs(opts.Root, old)
	if err != nil {
		return 0, InstalledPatch{}, err
	}
	path := filepath.Join(opts.Root, filepath.FromSlash(next.file))
	ours, err := os.ReadFile(path)
	if err != nil {
		return 0, InstalledPatch{}, fmt.Errorf("%s: %w", next.file, err)
	}
	if bytes.Equal(oldTheirs, next.theirs) && Hash([]byte(old.Patch)) == Hash(next.patch) {
		opts.say("%12s  %s\n", "identical", next.file)
		return 0, next.recorded(), nil
	}
	merged, conflict, err := merge3(ours, oldTheirs, next.theirs, "yours", "recipe old", "recipe new")
	if err != nil {
		return 0, InstalledPatch{}, err
	}
	if !conflict && strings.HasSuffix(next.file, ".go") && !hasConflictMarkers(merged) {
		formatted, err := processGo(opts.Root, next.file, merged)
		if err != nil {
			return 0, InstalledPatch{}, err
		}
		merged = formatted
	}
	conflicts := 0
	if conflict {
		conflicts = 1
		opts.say("%12s  %s\n", "conflict", next.file)
	} else if bytes.Equal(merged, ours) {
		opts.say("%12s  %s\n", "identical", next.file)
		return 0, next.recorded(), nil
	} else {
		opts.say("%12s  %s\n", "merged", next.file)
	}
	if !opts.Pretend {
		if err := os.WriteFile(path, merged, 0o644); err != nil {
			return conflicts, InstalledPatch{}, err
		}
	}
	return conflicts, next.recorded(), nil
}

// reversePatchesOnRemove unwinds recorded patches from last to first.
func reversePatchesOnRemove(opts Options, inst Installed) error {
	for i := len(inst.Patches) - 1; i >= 0; i-- {
		if _, err := reversePatch(opts, inst.Patches[i], "remove"); err != nil {
			return err
		}
	}
	return nil
}

// reversePatch 3-way merges Theirs → Base against Ours. Overlapping user
// edits stay in place unless --force.
func reversePatch(opts Options, rec InstalledPatch, action string) (int, error) {
	path := filepath.Join(opts.Root, filepath.FromSlash(rec.File))
	ours, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			opts.say("%12s  %s (already gone)\n", "skip", rec.File)
			return 0, nil
		}
		return 0, err
	}
	base := []byte(rec.Base)
	theirs, err := reconstructTheirs(opts.Root, rec)
	if err != nil {
		return 0, err
	}
	merged, conflict, err := merge3(ours, theirs, base, "yours", "recipe patch", "bogie stock")
	if err != nil {
		return 0, err
	}
	if conflict && !opts.Force {
		opts.say("%12s  %s was edited around the recipe patch; left in place (bogie recipe %s --force writes the reverse merge)\n", "keep", rec.File, action)
		return 1, nil
	}
	if !conflict && strings.HasSuffix(rec.File, ".go") && !hasConflictMarkers(merged) {
		formatted, err := processGo(opts.Root, rec.File, merged)
		if err != nil {
			return 0, err
		}
		merged = formatted
	}
	if bytes.Equal(merged, ours) && !conflict {
		opts.say("%12s  %s\n", "identical", rec.File)
		return 0, nil
	}
	if conflict {
		opts.say("%12s  %s\n", "conflict", rec.File)
	} else {
		opts.say("%12s  %s\n", "unpatch", rec.File)
	}
	if opts.Pretend {
		if conflict {
			return 1, nil
		}
		return 0, nil
	}
	if err := os.WriteFile(path, merged, 0o644); err != nil {
		return 0, err
	}
	if conflict {
		return 1, nil
	}
	return 0, nil
}

func reconstructTheirs(root string, rec InstalledPatch) ([]byte, error) {
	base := []byte(rec.Base)
	if rec.Patch == "" {
		return nil, fmt.Errorf("%s: recorded patch is empty", rec.File)
	}
	theirs, err := applyUnifiedDiff(base, rec.File, []byte(rec.Patch))
	if err != nil {
		return nil, fmt.Errorf("%s: recorded patch no longer applies: %w", rec.File, err)
	}
	if strings.HasSuffix(rec.File, ".go") {
		formatted, err := processGo(root, rec.File, theirs)
		if err != nil {
			return nil, err
		}
		theirs = formatted
	}
	return theirs, nil
}

func applyUnifiedDiff(base []byte, file string, patch []byte) ([]byte, error) {
	dir, err := os.MkdirTemp("", "bogie-recipe-patch-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	target := filepath.Join(dir, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(target, base, 0o644); err != nil {
		return nil, err
	}
	patchPath := filepath.Join(dir, "recipe.patch")
	body := patch
	if len(body) > 0 && body[len(body)-1] != '\n' {
		body = append(append([]byte{}, body...), '\n')
	}
	if err := os.WriteFile(patchPath, body, 0o644); err != nil {
		return nil, err
	}
	var last error
	for _, p := range []string{"-p1", "-p0"} {
		cmd := exec.Command("git", "apply", "--unsafe-paths", "--whitespace=nowarn", p, patchPath)
		cmd.Dir = dir
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			last = fmt.Errorf("git apply %s: %s", p, strings.TrimSpace(stderr.String()))
			// Restore Base; a failed apply may have left the file half-written.
			if werr := os.WriteFile(target, base, 0o644); werr != nil {
				return nil, werr
			}
			continue
		}
		out, err := os.ReadFile(target)
		if err != nil {
			return nil, err
		}
		return out, nil
	}
	if last == nil {
		last = errors.New("git apply failed")
	}
	return nil, last
}

func merge3(ours, base, theirs []byte, oursLabel, baseLabel, theirsLabel string) ([]byte, bool, error) {
	if base == nil {
		base = []byte{}
	}
	dir, err := os.MkdirTemp("", "bogie-recipe-merge-")
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	paths := []string{filepath.Join(dir, "ours"), filepath.Join(dir, "base"), filepath.Join(dir, "theirs")}
	for i, content := range [][]byte{ours, base, theirs} {
		if err := os.WriteFile(paths[i], content, 0o644); err != nil {
			return nil, false, err
		}
	}
	cmd := exec.Command("git", "merge-file", "-p", "-L", oursLabel, "-L", baseLabel, "-L", theirsLabel, paths[0], paths[1], paths[2])
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return stdout.Bytes(), false, nil
	case errors.As(err, &exitErr) && exitErr.ExitCode() > 0:
		return stdout.Bytes(), true, nil
	default:
		return nil, false, fmt.Errorf("git merge-file: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
}

func hasConflictMarkers(src []byte) bool {
	for _, l := range strings.Split(string(src), "\n") {
		if strings.HasPrefix(l, "<<<<<<< ") || strings.HasPrefix(l, ">>>>>>> ") {
			return true
		}
	}
	return false
}

func patchConflictError(n int) error {
	if n == 0 {
		return nil
	}
	return fmt.Errorf("%d file(s) have conflict markers; resolve them, then run bogie doctor", n)
}
