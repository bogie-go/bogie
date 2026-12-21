package recipes

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/tools/imports"

	"github.com/bogie-go/bogie/internal/markers"
)

func startFence(name string) string { return "// bogie:recipe:" + name + ":start" }
func endFence(name string) string   { return "// bogie:recipe:" + name + ":end" }

// Hash is the SHA-256 hex of b, recorded in bogie.recipes.yaml.
func Hash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type fence struct {
	start, end int // line indexes, inclusive
	body       string
}

func findFences(src, name string) []fence {
	lines := strings.Split(src, "\n")
	start, end := startFence(name), endFence(name)
	var out []fence
	for i := 0; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) != start {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == end {
				body := strings.Join(lines[i+1:j], "\n")
				out = append(out, fence{start: i, end: j, body: body})
				i = j
				break
			}
		}
	}
	return out
}

func fenceBody(code, indent string) string {
	code = strings.TrimRight(code, "\n")
	var b strings.Builder
	for i, line := range strings.Split(code, "\n") {
		if i > 0 {
			b.WriteByte('\n')
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		b.WriteString(indent)
		b.WriteString(strings.TrimRight(line, " \t"))
	}
	return b.String()
}

func renderFence(name, code, indent string) string {
	body := fenceBody(code, indent)
	var b strings.Builder
	b.WriteString(indent)
	b.WriteString(startFence(name))
	b.WriteByte('\n')
	if body != "" {
		b.WriteString(body)
		b.WriteByte('\n')
	}
	b.WriteString(indent)
	b.WriteString(endFence(name))
	return b.String()
}

// InsertFence puts a fenced block directly above the slot marker. A file
// that already has this recipe's fence for the same body is left as it is.
func InsertFence(src []byte, file, name, slot, code string) ([]byte, bool, error) {
	marker := "// " + SlotMarker(slot)
	lines := strings.Split(string(src), "\n")
	at := -1
	indent := ""
	for i, l := range lines {
		if strings.TrimSpace(l) != marker {
			continue
		}
		if at >= 0 {
			return nil, false, fmt.Errorf("%s: marker %s appears more than once; keep exactly one", file, marker)
		}
		at = i
		indent = l[:len(l)-len(strings.TrimLeft(l, " \t"))]
	}
	if at < 0 {
		return nil, false, fmt.Errorf("%s: marker %s not found; run bogie app:update if this app predates the recipe slots", file, marker)
	}
	want := fenceBody(code, indent)
	for _, f := range findFences(string(src), name) {
		if strings.TrimSpace(f.body) == strings.TrimSpace(want) {
			return src, false, nil
		}
	}
	block := strings.Split(renderFence(name, code, indent), "\n")
	next := append([]string{}, lines[:at]...)
	next = append(next, block...)
	next = append(next, lines[at:]...)
	return []byte(strings.Join(next, "\n")), true, nil
}

// RemoveFences strips every fenced block of this recipe from src.
func RemoveFences(src []byte, name string) ([]byte, bool) {
	fences := findFences(string(src), name)
	if len(fences) == 0 {
		return src, false
	}
	lines := strings.Split(string(src), "\n")
	drop := map[int]bool{}
	for _, f := range fences {
		for i := f.start; i <= f.end; i++ {
			drop[i] = true
		}
	}
	var kept []string
	for i, l := range lines {
		if !drop[i] {
			kept = append(kept, l)
		}
	}
	return []byte(strings.Join(kept, "\n")), true
}

// ReplaceFence swaps the i-th fence of this recipe for new code. i is the
// order of inserts that share a file, matching add.
func ReplaceFence(src []byte, name string, i int, code string) ([]byte, bool, error) {
	fences := findFences(string(src), name)
	if i < 0 || i >= len(fences) {
		return src, false, fmt.Errorf("no fenced block %d for recipe %s", i, name)
	}
	lines := strings.Split(string(src), "\n")
	f := fences[i]
	indent := lines[f.start][:len(lines[f.start])-len(strings.TrimLeft(lines[f.start], " \t"))]
	block := strings.Split(renderFence(name, code, indent), "\n")
	next := append([]string{}, lines[:f.start]...)
	next = append(next, block...)
	next = append(next, lines[f.end+1:]...)
	return []byte(strings.Join(next, "\n")), true, nil
}

// FenceBodies returns the current fenced bodies of this recipe in src.
func FenceBodies(src []byte, name string) []string {
	var out []string
	for _, f := range findFences(string(src), name) {
		out = append(out, f.body)
	}
	return out
}

func formatGo(root, path string, src []byte, extra []string) ([]byte, error) {
	if !strings.HasSuffix(path, ".go") {
		return src, nil
	}
	var err error
	for _, imp := range extra {
		src, _, err = markers.AddImport(src, imp)
		if err != nil {
			return nil, fmt.Errorf("%s: import %s: %w", path, imp, err)
		}
	}
	return processGo(root, path, src)
}

func pruneGo(root, path string, src []byte) ([]byte, error) {
	if !strings.HasSuffix(path, ".go") {
		return src, nil
	}
	return processGo(root, path, src)
}

// processGo is goimports then gofmt: missing imports added, unused ones
// dropped, groups sorted. A file goimports cannot load still goes through
// gofmt so a syntax error is named.
func processGo(root, path string, src []byte) ([]byte, error) {
	abs := filepath.Join(root, filepath.FromSlash(path))
	out, err := imports.Process(abs, src, &imports.Options{Comments: true, TabIndent: true, TabWidth: 8})
	if err != nil {
		formatted, ferr := markers.Format(src)
		if ferr != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return formatted, nil
	}
	return out, nil
}
