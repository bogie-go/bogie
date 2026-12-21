package commands

import (
	"bytes"
	"strings"
)

// Recipe slots added for declarative recipes (issue #71). bogie recipe is a
// later change; these markers are the wiring points it will insert above.
// app:update's three-way merge brings them into an untouched app. An app
// whose Application.Close already starts with the channels hub close lands
// on the same lines as the new marker, so the merge conflicts; the helpers
// here keep both, then fill any slot the merge left out.

const (
	bootCallOld = "core, err := Boot(ctx, os.Stderr)"
	bootCallNew = "core, err := Boot(ctx, os.Stderr, bootOpts...)"

	bootSlot = "\t// Recipes append BootOptions here, before Boot opens the database pool.\n" +
		"\tvar bootOpts []BootOption\n" +
		"\t// bogie:boot\n" +
		"\t" + bootCallNew

	closeSlot = "\t// Recipe cleanup on shutdown, before the store closes.\n" +
		"\t// bogie:close\n"

	middlewareSlot = "\n\t// Recipe middleware, after the core middleware and before controller routes.\n" +
		"\t// bogie:middleware\n"

	closeAnchor     = "func (a *Application) Close() {"
	channelClose    = "_ = a.Server.Channels.Close()"
	storeCloseGuard = "if a.Store != nil {"
)

// applyRecipeSlots fills the recipe markers on the merge results, resolving
// the Close() overlap with a channels hub close when that is the only clash.
func applyRecipeSlots(results []result, ours map[string][]byte) []result {
	for i, r := range results {
		if r.path != "app/application.go" && r.path != "app/controllers/routes.go" {
			continue
		}
		src := r.content
		if src == nil {
			src = ours[r.path]
		}
		if src == nil {
			continue
		}
		if r.op == opConflict || hasConflictMarkers(src) {
			resolved, ok := resolveCloseSlotConflict(src)
			if !ok {
				continue
			}
			src = resolved
			results[i].op = opMerged
			results[i].content = src
		}
		out := ensureRecipeSlots(r.path, src)
		if bytes.Equal(out, src) {
			continue
		}
		results[i].content = out
		if results[i].op == opIdentical || results[i].op == opKept {
			results[i].op = opMerged
		}
		if results[i].content == nil {
			results[i].content = out
		}
	}
	return results
}

// ensureRecipeSlots inserts any missing recipe marker into path's content.
// Idempotent: a file that already has the marker is left as it is. A file
// whose anchors are gone is left as it is too; doctor then names the missing
// marker.
func ensureRecipeSlots(path string, src []byte) []byte {
	switch path {
	case "app/application.go":
		src = ensureBootSlot(src)
		return ensureCloseSlot(src)
	case "app/controllers/routes.go":
		return ensureMiddlewareSlot(src)
	default:
		return src
	}
}

func ensureBootSlot(src []byte) []byte {
	if bytes.Contains(src, []byte("// bogie:boot")) {
		return src
	}
	s := string(src)
	// bootCallNew starts with bootCallOld, so a file that already passes
	// bootOpts must not be rewritten a second time.
	if strings.Contains(s, bootCallNew) || !strings.Contains(s, bootCallOld) {
		return src
	}
	return []byte(strings.Replace(s, bootCallOld, bootSlot, 1))
}

func ensureCloseSlot(src []byte) []byte {
	if bytes.Contains(src, []byte("// bogie:close")) {
		return src
	}
	s := string(src)
	at := strings.Index(s, closeAnchor)
	if at < 0 {
		return src
	}
	body := at + len(closeAnchor)
	rest := s[body:]
	if i := strings.Index(rest, "\n\t"+storeCloseGuard); i >= 0 {
		insertAt := body + i + 1
		return []byte(s[:insertAt] + closeSlot + s[insertAt:])
	}
	// No store close to sit above: put the slot at the end of Close, before
	// its closing brace, so a hand-written body keeps its own first line.
	end := closeBodyEnd(s, body)
	if end < 0 {
		return src
	}
	insert := closeSlot
	if end > 0 && s[end-1] != '\n' {
		insert = "\n" + insert
	}
	return []byte(s[:end] + insert + s[end:])
}

// closeBodyEnd is the index of the closing brace of Application.Close,
// given the index just after the opening brace. Nested braces in the body
// are counted; a Close this cannot parse is left alone.
func closeBodyEnd(s string, body int) int {
	depth := 1
	for i := body; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func ensureMiddlewareSlot(src []byte) []byte {
	if bytes.Contains(src, []byte("// bogie:middleware")) {
		return src
	}
	s := string(src)
	use := strings.Index(s, "\tr.Use(")
	if use < 0 {
		return src
	}
	// The core middleware call ends at the first line that is only ")".
	rest := s[use:]
	endRel := strings.Index(rest, "\n\t)\n")
	if endRel < 0 {
		return src
	}
	insertAt := use + endRel + len("\n\t)\n")
	return []byte(s[:insertAt] + middlewareSlot + s[insertAt:])
}

// resolveCloseSlotConflict keeps both sides of a Close() hunk whose theirs
// side is the new bogie:close slot and whose ours side is the channels hub
// close (or empty). Any other conflict is left for the user.
func resolveCloseSlotConflict(src []byte) ([]byte, bool) {
	lines := strings.Split(string(src), "\n")
	var out []string
	resolved := false
	for i := 0; i < len(lines); i++ {
		if !strings.HasPrefix(lines[i], "<<<<<<< ") {
			out = append(out, lines[i])
			continue
		}
		ours, theirs, next, ok := readConflictHunk(lines, i)
		if !ok || !closeSlotHunk(ours, theirs) {
			return src, false
		}
		out = append(out, ours...)
		out = append(out, theirs...)
		resolved = true
		i = next - 1
	}
	if !resolved {
		return src, false
	}
	joined := []byte(strings.Join(out, "\n"))
	if hasConflictMarkers(joined) {
		return src, false
	}
	return joined, true
}

func readConflictHunk(lines []string, start int) (ours, theirs []string, next int, ok bool) {
	i := start + 1
	for i < len(lines) && lines[i] != "=======" {
		if strings.HasPrefix(lines[i], "<<<<<<< ") || strings.HasPrefix(lines[i], ">>>>>>> ") {
			return nil, nil, 0, false
		}
		ours = append(ours, lines[i])
		i++
	}
	if i >= len(lines) || lines[i] != "=======" {
		return nil, nil, 0, false
	}
	i++
	for i < len(lines) && !strings.HasPrefix(lines[i], ">>>>>>> ") {
		if strings.HasPrefix(lines[i], "<<<<<<< ") || lines[i] == "=======" {
			return nil, nil, 0, false
		}
		theirs = append(theirs, lines[i])
		i++
	}
	if i >= len(lines) {
		return nil, nil, 0, false
	}
	return ours, theirs, i + 1, true
}

func closeSlotHunk(ours, theirs []string) bool {
	if !containsMarker(theirs, "// bogie:close") {
		return false
	}
	for _, l := range theirs {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "//") {
			continue
		}
		return false
	}
	for _, l := range ours {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "//") || t == channelClose {
			continue
		}
		return false
	}
	return true
}

func containsMarker(lines []string, marker string) bool {
	for _, l := range lines {
		if strings.TrimSpace(l) == marker {
			return true
		}
	}
	return false
}
