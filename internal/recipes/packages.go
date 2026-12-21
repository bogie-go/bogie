package recipes

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func goIn(root string, out io.Writer, args ...string) error {
	cmd := exec.Command("go", args...)
	cmd.Dir = root
	cmd.Stdout = out
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go %s: %w", strings.Join(args, " "), err)
	}
	return nil
}

// localReplaces returns the modules a local recipe can satisfy from its
// own go.mod, so an untagged version is not looked up on the proxy.
func localReplaces(recipeDir string, packages []string) []string {
	mod := ModulePath(recipeDir)
	if mod == "" {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, p := range packages {
		m := PackageModule(p)
		if m == mod && !seen[m] {
			out = append(out, m)
			seen[m] = true
		}
	}
	return out
}

func applyPackages(root, recipeDir string, packages []string, local bool, out io.Writer, pretend bool, say func(string, ...any)) ([]string, error) {
	var replaces []string
	if local {
		replaces = localReplaces(recipeDir, packages)
	}
	for _, mod := range replaces {
		abs, err := filepath.Abs(recipeDir)
		if err != nil {
			return nil, err
		}
		say("%12s  go mod edit -replace %s=%s\n", verb(pretend), mod, abs)
		if pretend {
			continue
		}
		if err := goIn(root, out, "mod", "edit", "-replace", mod+"="+abs); err != nil {
			return nil, err
		}
	}
	for _, pkg := range packages {
		mod, ver := PackageModule(pkg), PackageVersion(pkg)
		spec := mod
		if ver != "" && !contains(replaces, mod) {
			spec = mod + "@" + ver
		} else if contains(replaces, mod) {
			// A local replace ignores the proxy; require a version the
			// replace can satisfy even when that tag is not published yet.
			if ver == "" {
				ver = "v0.0.0"
			}
			spec = mod + "@" + ver
		}
		say("%12s  go get %s\n", verb(pretend), spec)
		if pretend {
			continue
		}
		if err := goIn(root, out, "get", spec); err != nil {
			if contains(replaces, mod) {
				// The tagged version is not on the proxy; pin a dummy
				// version and let the replace point at the local tree.
				if err2 := goIn(root, out, "mod", "edit", "-require", mod+"@v0.0.0"); err2 != nil {
					return nil, err
				}
				continue
			}
			return nil, err
		}
	}
	return replaces, nil
}

func dropReplaces(root string, replaces []string, out io.Writer, pretend bool, say func(string, ...any)) error {
	for _, mod := range replaces {
		say("%12s  go mod edit -dropreplace %s\n", verb(pretend), mod)
		if pretend {
			continue
		}
		if err := goIn(root, out, "mod", "edit", "-dropreplace", mod); err != nil {
			return err
		}
	}
	return nil
}

func tidy(root string, out io.Writer, pretend bool, say func(string, ...any)) error {
	say("%12s  go mod tidy\n", verb(pretend))
	if pretend {
		return nil
	}
	return goIn(root, out, "mod", "tidy")
}

func verb(pretend bool) string {
	if pretend {
		return "would"
	}
	return "run"
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}
