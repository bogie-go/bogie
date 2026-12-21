package recipes

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// CheckBogie reports whether this Bogie satisfies the recipe's constraint.
// Development builds (dev, a pseudo-version, +dirty) satisfy any constraint:
// they are the tree that is about to become the next tag.
func CheckBogie(constraint, version string) error {
	constraint = strings.TrimSpace(constraint)
	if constraint == "" {
		return nil
	}
	if isDevVersion(version) {
		return nil
	}
	cur, ok := parseSemver(version)
	if !ok {
		return fmt.Errorf("this Bogie is %s, which is not a release version the recipe can check against %q", version, constraint)
	}
	for _, part := range splitConstraint(constraint) {
		op, want, err := parseConstraintPart(part)
		if err != nil {
			return err
		}
		if !compareSemver(cur, op, want) {
			return fmt.Errorf("recipe needs bogie %s; this is %s", constraint, version)
		}
	}
	return nil
}

func isDevVersion(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" || v == "dev" || v == "(devel)" {
		return true
	}
	if strings.HasPrefix(v, "dev+") || strings.HasPrefix(v, "dev-") {
		return true
	}
	if strings.Contains(v, "+dirty") {
		return true
	}
	// go install from a clone stamps a pseudo-version:
	// v0.0.0-<date>-<commit>, or v1.2.2-0.<date>-<commit> after a tag.
	if pseudoVersion.MatchString(v) {
		return true
	}
	return false
}

var pseudoVersion = regexp.MustCompile(`\d{14}-[0-9a-fA-F]+`)

func splitConstraint(c string) []string {
	c = strings.ReplaceAll(c, ",", " ")
	return strings.Fields(c)
}

func parseConstraintPart(part string) (op string, ver semver, err error) {
	part = strings.TrimSpace(part)
	for _, candidate := range []string{">=", "<=", ">", "<", "="} {
		if strings.HasPrefix(part, candidate) {
			v, ok := parseSemver(strings.TrimSpace(part[len(candidate):]))
			if !ok {
				return "", semver{}, fmt.Errorf("recipe bogie constraint %q is not a version", part)
			}
			return candidate, v, nil
		}
	}
	v, ok := parseSemver(part)
	if !ok {
		return "", semver{}, fmt.Errorf("recipe bogie constraint %q is not a version", part)
	}
	return "=", v, nil
}

type semver struct {
	major, minor, patch int
}

func parseSemver(v string) (semver, bool) {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) < 1 || len(parts) > 3 {
		return semver{}, false
	}
	var n [3]int
	for i, p := range parts {
		if p == "" {
			return semver{}, false
		}
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 {
			return semver{}, false
		}
		n[i] = x
	}
	return semver{n[0], n[1], n[2]}, true
}

func compareSemver(cur semver, op string, want semver) bool {
	c := cmpSemver(cur, want)
	switch op {
	case ">=":
		return c >= 0
	case "<=":
		return c <= 0
	case ">":
		return c > 0
	case "<":
		return c < 0
	default:
		return c == 0
	}
}

func cmpSemver(a, b semver) int {
	if a.major != b.major {
		return a.major - b.major
	}
	if a.minor != b.minor {
		return a.minor - b.minor
	}
	return a.patch - b.patch
}
