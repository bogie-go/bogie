package commands

import (
	"bytes"
	"fmt"
)

// The only names app:update uses for the root Server. Generators, destroy
// and doctor know server.go alone; this file is what moves an older app.
const (
	rootServerPath       = "app/controllers/server.go"
	legacyRootServerPath = "app/controllers/application.go"
)

// rootServerRename is what app:update decided about moving the root Server
// from app/controllers/application.go to app/controllers/server.go. The
// per-file merge cannot see a rename: without this, the old file would be
// retired (left in place) and the new one created from the template,
// dropping every field a generator or the user had added.
type rootServerRename struct {
	migrate      bool // ours still has only the legacy file
	removeLegacy bool // application.go should go once server.go is written
}

// planRootServerRename rewrites ours and base so the merge sees server.go.
// migrate is true when the app still has only application.go: that content
// becomes ours for server.go, and a clean merge removes the old file.
// When both files exist and are identical, the leftover application.go is
// removed and server.go is merged as usual. When they exist and differ,
// the update refuses rather than guessing which file is the Server.
func planRootServerRename(ours, base, theirs map[string][]byte) (rootServerRename, error) {
	if _, ok := theirs[rootServerPath]; !ok {
		return rootServerRename{}, nil
	}
	legacy, current := legacyRootServerPath, rootServerPath
	oLegacy, hasLegacy := ours[legacy]
	oNew, hasNew := ours[current]

	switch {
	case hasLegacy && hasNew:
		if bytes.Equal(oLegacy, oNew) {
			delete(ours, legacy)
			remapBaseRootServer(base)
			return rootServerRename{removeLegacy: true}, nil
		}
		return rootServerRename{}, fmt.Errorf("app:update: both %s and %s exist and differ; keep the Server in %s, remove the other, then run app:update again", legacy, current, current)
	case hasLegacy:
		ours[current] = oLegacy
		delete(ours, legacy)
		remapBaseRootServer(base)
		return rootServerRename{migrate: true, removeLegacy: true}, nil
	default:
		remapBaseRootServer(base)
		return rootServerRename{}, nil
	}
}

// remapBaseRootServer makes base's root Server sit at server.go, whether
// the recorded version generated application.go or this version generates
// server.go. A nil base (two-way report) is left alone.
func remapBaseRootServer(base map[string][]byte) {
	if base == nil {
		return
	}
	legacy, current := legacyRootServerPath, rootServerPath
	if _, ok := base[current]; ok {
		delete(base, legacy)
		return
	}
	if b, ok := base[legacy]; ok {
		base[current] = b
		delete(base, legacy)
	}
}

// finishRootServerRename adjusts the merge report so a rename actually
// lands on disk. An untouched legacy file remapped onto server.go looks
// identical to theirs, and identical writes nothing: the new path would
// never appear. A clean migrate therefore writes server.go and removes
// application.go. A conflict writes server.go with markers and keeps
// application.go, so the original is still there to recover from.
func finishRootServerRename(results []result, plan rootServerRename, ours, theirs map[string][]byte) []result {
	if !plan.migrate && !plan.removeLegacy {
		return results
	}
	legacy, current := legacyRootServerPath, rootServerPath
	conflicted := false

	if plan.migrate {
		found := false
		for i, r := range results {
			if r.path != current {
				continue
			}
			found = true
			if r.op == opConflict {
				conflicted = true
			}
			// server.go is not on disk yet. identical and kept write
			// nothing in a normal merge, because the file is already
			// there; after a rename it is not, so the remapped content
			// (the user's application.go) has to be written.
			if r.content == nil && r.op != opConflict {
				content := ours[current]
				if content == nil {
					content = theirs[current]
				}
				op := r.op
				if op == opIdentical || op == opKept {
					op = opUpdated
				}
				results[i] = result{current, op, content}
			}
			break
		}
		if !found {
			results = append(results, result{current, opCreate, theirs[current]})
		}
	} else {
		for _, r := range results {
			if r.path == current && r.op == opConflict {
				conflicted = true
			}
		}
	}

	if plan.removeLegacy && !conflicted {
		results = append(results, result{legacy, opRemove, nil})
	}
	return results
}

// leftoverLegacyRootServer reports whether the app still has the old root
// Server file, so app:update can finish a rename even when bogie.toml
// already records this version (a previous run that conflicted, or a
// hand-moved bogie.toml).
func leftoverLegacyRootServer(ours map[string][]byte) bool {
	_, ok := ours[legacyRootServerPath]
	return ok
}
