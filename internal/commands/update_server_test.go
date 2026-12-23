package commands

import (
	"bytes"
	"strings"
	"testing"

	"github.com/bogie-go/bogie/internal/scaffold"
	"github.com/bogie-go/bogie/templates"
)

func TestPlanRootServerRenameMovesLegacyOntoServerGo(t *testing.T) {
	legacy := []byte("legacy server\n")
	ours := map[string][]byte{legacyRootServerPath: legacy, "keep.go": []byte("k\n")}
	base := map[string][]byte{legacyRootServerPath: []byte("base\n")}
	theirs := map[string][]byte{rootServerPath: []byte("theirs\n")}

	plan, err := planRootServerRename(ours, base, theirs)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.migrate || !plan.removeLegacy {
		t.Errorf("plan = %+v, want migrate and removeLegacy", plan)
	}
	if _, ok := ours[legacyRootServerPath]; ok {
		t.Error("legacy path still in ours")
	}
	if !bytes.Equal(ours[rootServerPath], legacy) {
		t.Errorf("ours server.go = %q", ours[rootServerPath])
	}
	if _, ok := base[legacyRootServerPath]; ok {
		t.Error("legacy path still in base")
	}
	if string(base[rootServerPath]) != "base\n" {
		t.Errorf("base server.go = %q", base[rootServerPath])
	}
}

func TestPlanRootServerRenameRefusesTwoDifferentFiles(t *testing.T) {
	ours := map[string][]byte{
		legacyRootServerPath: []byte("old\n"),
		rootServerPath:       []byte("new\n"),
	}
	_, err := planRootServerRename(ours, nil, map[string][]byte{rootServerPath: []byte("new\n")})
	if err == nil || !strings.Contains(err.Error(), "both") || !strings.Contains(err.Error(), rootServerPath) {
		t.Fatalf("err = %v, want a refusal naming both files", err)
	}
}

func TestPlanRootServerRenameDropsAnIdenticalLeftover(t *testing.T) {
	same := []byte("same\n")
	ours := map[string][]byte{
		legacyRootServerPath: same,
		rootServerPath:       append([]byte(nil), same...),
	}
	plan, err := planRootServerRename(ours, map[string][]byte{rootServerPath: same}, map[string][]byte{rootServerPath: same})
	if err != nil {
		t.Fatal(err)
	}
	if plan.migrate || !plan.removeLegacy {
		t.Errorf("plan = %+v, want removeLegacy without migrate", plan)
	}
	if _, ok := ours[legacyRootServerPath]; ok {
		t.Error("identical leftover still in ours")
	}
}

func TestFinishRootServerRenameWritesAnUntouchedMove(t *testing.T) {
	content := []byte("server\n")
	ours := map[string][]byte{rootServerPath: content}
	theirs := map[string][]byte{rootServerPath: content}
	results := []result{{rootServerPath, opIdentical, nil}}
	got := finishRootServerRename(results, rootServerRename{migrate: true, removeLegacy: true}, ours, theirs)
	byPath := map[string]result{}
	for _, r := range got {
		byPath[r.path] = r
	}
	if byPath[rootServerPath].op != opUpdated || !bytes.Equal(byPath[rootServerPath].content, content) {
		t.Errorf("server.go = %+v, want updated with content", byPath[rootServerPath])
	}
	if byPath[legacyRootServerPath].op != opRemove {
		t.Errorf("legacy = %+v, want remove", byPath[legacyRootServerPath])
	}
}

func TestFinishRootServerRenameKeepsLegacyOnConflict(t *testing.T) {
	results := []result{{rootServerPath, opConflict, []byte("<<<<<<<\n")}}
	got := finishRootServerRename(results, rootServerRename{migrate: true, removeLegacy: true}, nil, nil)
	for _, r := range got {
		if r.path == legacyRootServerPath {
			t.Errorf("conflict removed the legacy file: %+v", r)
		}
	}
}

// applyRootServerUpdate is the merge app:update would run for the root
// Server, without the module proxy: theirs is this Bogie's templates, base
// is those templates with the Server under the old name.
func applyRootServerUpdate(t *testing.T, ours map[string][]byte, customize func([]byte) []byte) (map[string][]byte, []result) {
	t.Helper()
	dir := t.TempDir()
	vars := scaffold.Vars{
		Name: "blog", Module: "example.com/blog", EnvPrefix: "BLOG", DBName: "blog",
		LayoutVersion: "v1.2.2", IDScheme: "bigint", Mascot: templates.MascotDataURI(),
	}
	if _, err := scaffold.Render(templates.App, "app", dir, vars, scaffold.Options{}); err != nil {
		t.Fatal(err)
	}
	theirs, err := readTree(dir)
	if err != nil {
		t.Fatal(err)
	}
	base := map[string][]byte{}
	for p, b := range theirs {
		base[p] = b
	}
	base[legacyRootServerPath] = append([]byte(nil), theirs[rootServerPath]...)
	delete(base, rootServerPath)

	if ours == nil {
		ours = map[string][]byte{}
		for p, b := range base {
			ours[p] = append([]byte(nil), b...)
		}
	}
	if customize != nil {
		ours[legacyRootServerPath] = customize(ours[legacyRootServerPath])
	}

	plan, err := planRootServerRename(ours, base, theirs)
	if err != nil {
		t.Fatal(err)
	}
	results, err := merge(ours, base, theirs, "v1.2.1", "v1.2.2")
	if err != nil {
		t.Fatal(err)
	}
	results = finishRootServerRename(results, plan, ours, theirs)

	after := map[string][]byte{}
	for p, b := range ours {
		after[p] = b
	}
	for _, r := range results {
		if r.op == opRemove {
			delete(after, r.path)
			continue
		}
		if r.content != nil {
			after[r.path] = r.content
		}
	}
	return after, results
}

func TestAppUpdateMigratesACleanLegacyRootServer(t *testing.T) {
	after, results := applyRootServerUpdate(t, nil, nil)
	if _, ok := after[legacyRootServerPath]; ok {
		t.Error("clean migrate left application.go")
	}
	body, ok := after[rootServerPath]
	if !ok {
		t.Fatal("clean migrate did not write server.go")
	}
	if !bytes.Contains(body, []byte("// bogie:controllers")) || !bytes.Contains(body, []byte("type Server struct")) {
		t.Errorf("server.go lost the Server or its marker:\n%s", body)
	}
	var sawRemove bool
	for _, r := range results {
		if r.path == legacyRootServerPath && r.op == opRemove {
			sawRemove = true
		}
		if r.op == opConflict {
			t.Errorf("clean migrate conflicted: %+v", r)
		}
	}
	if !sawRemove {
		t.Error("clean migrate did not report removing application.go")
	}
}

func TestAppUpdateMigratesACustomizedLegacyRootServer(t *testing.T) {
	after, results := applyRootServerUpdate(t, nil, func(src []byte) []byte {
		return append(src, []byte("\n// mine: a field the generator did not write\n")...)
	})
	if _, ok := after[legacyRootServerPath]; ok {
		t.Error("customized migrate left application.go")
	}
	body := after[rootServerPath]
	if !bytes.Contains(body, []byte("// mine: a field the generator did not write")) {
		t.Errorf("customization was lost:\n%s", body)
	}
	if !bytes.Contains(body, []byte("// bogie:controllers")) {
		t.Errorf("marker lost:\n%s", body)
	}
	for _, r := range results {
		if r.op == opConflict {
			t.Errorf("customized migrate conflicted: %+v", r)
		}
	}
}

func TestAppUpdateKeepsLegacyWhenTheRootServerConflicts(t *testing.T) {
	dir := t.TempDir()
	vars := scaffold.Vars{
		Name: "blog", Module: "example.com/blog", EnvPrefix: "BLOG", DBName: "blog",
		LayoutVersion: "v1.2.2", IDScheme: "bigint", Mascot: templates.MascotDataURI(),
	}
	if _, err := scaffold.Render(templates.App, "app", dir, vars, scaffold.Options{}); err != nil {
		t.Fatal(err)
	}
	theirs, err := readTree(dir)
	if err != nil {
		t.Fatal(err)
	}
	baseServer := append([]byte(nil), theirs[rootServerPath]...)
	// Change the same line on both sides so git merge-file conflicts.
	oursServer := bytes.Replace(baseServer, []byte("type Server struct {"), []byte("type Server struct { // yours"), 1)
	theirs[rootServerPath] = bytes.Replace(baseServer, []byte("type Server struct {"), []byte("type Server struct { // theirs"), 1)

	ours := map[string][]byte{legacyRootServerPath: oursServer}
	base := map[string][]byte{legacyRootServerPath: baseServer}
	plan, err := planRootServerRename(ours, base, theirs)
	if err != nil {
		t.Fatal(err)
	}
	results, err := merge(ours, base, theirs, "v1.2.1", "v1.2.2")
	if err != nil {
		t.Fatal(err)
	}
	results = finishRootServerRename(results, plan, ours, theirs)
	var conflict, removed bool
	for _, r := range results {
		if r.path == rootServerPath && r.op == opConflict {
			conflict = true
			if !bytes.Contains(r.content, []byte("<<<<<<<")) {
				t.Errorf("conflicted server.go lacks markers:\n%s", r.content)
			}
		}
		if r.path == legacyRootServerPath && r.op == opRemove {
			removed = true
		}
	}
	if !conflict {
		t.Fatal("expected a conflict on server.go")
	}
	if removed {
		t.Error("a conflict removed application.go")
	}
}
