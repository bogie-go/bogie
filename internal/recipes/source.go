package recipes

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

const officialPrefix = "github.com/bogie-go/"

// Spec is a recipe as the user typed it, split into source and optional ref.
type Spec struct {
	Raw    string
	Source string
	Ref    string
}

// Resolved is a recipe on disk, ready to read.
type Resolved struct {
	Spec     Spec
	Dir      string
	Ref      string
	Local    bool
	cleanup  string
	Manifest Manifest
}

// ParseSpec splits recipe[@ref]. A local path keeps @ only when the part
// after it has no slash, so a directory named with @ still works.
func ParseSpec(raw string) (Spec, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Spec{}, fmt.Errorf("recipe: a name, a repo or a path is required")
	}
	source, ref := raw, ""
	if i := strings.LastIndex(raw, "@"); i > 0 {
		after := raw[i+1:]
		if after != "" && !strings.Contains(after, "/") && !strings.Contains(after, string(filepath.Separator)) {
			source, ref = raw[:i], after
		}
	}
	return Spec{Raw: raw, Source: source, Ref: ref}, nil
}

// Resolve finds the recipe: a local directory, a repo URL, or a bare name
// under github.com/bogie-go. When ref is omitted for a remote, the latest
// semver tag is used, or the default branch if the repo has no tags.
func Resolve(raw string) (*Resolved, error) {
	spec, err := ParseSpec(raw)
	if err != nil {
		return nil, err
	}
	if dir, ok := localDir(spec.Source); ok {
		return resolveLocal(spec, dir)
	}
	url := remoteURL(spec.Source)
	ref := spec.Ref
	if ref == "" {
		picked, err := latestRef(url)
		if err != nil {
			return nil, err
		}
		ref = picked
	}
	dir, err := os.MkdirTemp("", "bogie-recipe-")
	if err != nil {
		return nil, err
	}
	if err := cloneRepo(url, ref, dir); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	man, err := ParseManifest(dir)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	resolvedRef := ref
	if sha, err := gitOutput(dir, "rev-parse", "HEAD"); err == nil && spec.Ref == "" && !looksLikeTag(ref) {
		resolvedRef = strings.TrimSpace(sha)
	} else if spec.Ref != "" {
		resolvedRef = spec.Ref
	}
	return &Resolved{Spec: spec, Dir: dir, Ref: resolvedRef, Local: false, cleanup: dir, Manifest: man}, nil
}

// resolveLocalRef copies a local git recipe at ref into a temp dir, so
// update can three-way merge against the version that was installed
// without checking out the author's working tree.
func resolveLocalRef(source, ref string) (*Resolved, error) {
	dir, ok := localDir(source)
	if !ok {
		return nil, fmt.Errorf("recipe %s: not a local directory", source)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "bogie-recipe-old-")
	if err != nil {
		return nil, err
	}
	if err := gitRun("", "clone", "--quiet", abs, tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}
	if err := gitRun(tmp, "checkout", "--quiet", ref); err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}
	man, err := ParseManifest(tmp)
	if err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}
	return &Resolved{Spec: Spec{Source: source, Ref: ref}, Dir: tmp, Ref: ref, Local: true, cleanup: tmp, Manifest: man}, nil
}

// Close removes a clone made by Resolve. A local directory is left alone.
func (r *Resolved) Close() {
	if r != nil && r.cleanup != "" {
		_ = os.RemoveAll(r.cleanup)
		r.cleanup = ""
	}
}

func resolveLocal(spec Spec, dir string) (*Resolved, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("recipe %s: %w", spec.Source, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("recipe %s: not a directory", spec.Source)
	}
	// A local tree is read as it sits: checking out @ref would rewrite the
	// author's working copy. The recorded ref is HEAD, or "local".
	ref := spec.Ref
	if ref == "" {
		if sha, err := gitOutput(abs, "rev-parse", "--short", "HEAD"); err == nil {
			ref = strings.TrimSpace(sha)
		} else {
			ref = "local"
		}
	}
	man, err := ParseManifest(abs)
	if err != nil {
		return nil, err
	}
	return &Resolved{Spec: spec, Dir: abs, Ref: ref, Local: true, Manifest: man}, nil
}

func localDir(source string) (string, bool) {
	if source == "" {
		return "", false
	}
	if strings.HasPrefix(source, ".") || strings.HasPrefix(source, "/") || filepath.IsAbs(source) {
		return source, true
	}
	if info, err := os.Stat(source); err == nil && info.IsDir() {
		return source, true
	}
	return "", false
}

func remoteURL(source string) string {
	source = strings.TrimSuffix(source, ".git")
	if strings.Contains(source, "://") {
		return source
	}
	if strings.HasPrefix(source, "git@") {
		return source
	}
	if !strings.Contains(source, "/") {
		return "https://" + officialPrefix + source
	}
	if strings.HasPrefix(source, "github.com/") || strings.HasPrefix(source, "gitlab.com/") || strings.Contains(source, ".") {
		return "https://" + source
	}
	return "https://" + source
}

func latestRef(url string) (string, error) {
	out, err := gitOutput("", "ls-remote", "--tags", "--refs", url)
	if err != nil {
		return "", fmt.Errorf("recipe: list tags of %s: %w", url, err)
	}
	var tags []string
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		tag := strings.TrimPrefix(fields[1], "refs/tags/")
		if _, ok := parseSemver(tag); ok && !isPrerelease(tag) {
			tags = append(tags, tag)
		}
	}
	if len(tags) > 0 {
		sort.Slice(tags, func(i, j int) bool {
			a, _ := parseSemver(tags[i])
			b, _ := parseSemver(tags[j])
			return cmpSemver(a, b) > 0
		})
		return tags[0], nil
	}
	head, err := gitOutput("", "ls-remote", "--symref", url, "HEAD")
	if err != nil {
		return "", fmt.Errorf("recipe: default branch of %s: %w", url, err)
	}
	for _, line := range strings.Split(head, "\n") {
		if strings.HasPrefix(line, "ref:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				return strings.TrimPrefix(fields[1], "refs/heads/"), nil
			}
		}
	}
	return "HEAD", nil
}

func isPrerelease(tag string) bool {
	tag = strings.TrimPrefix(tag, "v")
	return strings.Contains(tag, "-")
}

func looksLikeTag(ref string) bool {
	_, ok := parseSemver(ref)
	return ok
}

func cloneRepo(url, ref, dest string) error {
	if looksLikeTag(ref) || ref == "HEAD" || !looksLikeSHA(ref) {
		if err := gitRun("", "clone", "--quiet", "--depth", "1", "--branch", ref, url, dest); err == nil {
			return nil
		}
	}
	if err := gitRun("", "clone", "--quiet", url, dest); err != nil {
		return fmt.Errorf("recipe: clone %s: %w", url, err)
	}
	if ref != "" && ref != "HEAD" {
		if err := gitRun(dest, "checkout", "--quiet", ref); err != nil {
			return fmt.Errorf("recipe: checkout %s: %w", ref, err)
		}
	}
	return nil
}

func looksLikeSHA(ref string) bool {
	if len(ref) < 7 || len(ref) > 40 {
		return false
	}
	for _, c := range ref {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

func gitRun(dir string, args ...string) error {
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(string(out)))
	}
	return nil
}

func gitOutput(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.Output()
	if err != nil {
		var stderr []byte
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			stderr = ee.Stderr
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(string(stderr)))
	}
	return string(out), nil
}

// ModulePath reads the module line of dir/go.mod, or "" if there is none.
func ModulePath(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module "))
		}
	}
	return ""
}
