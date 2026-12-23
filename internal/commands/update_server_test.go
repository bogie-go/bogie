package commands

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bogie-go/bogie/internal/generate"
	"github.com/bogie-go/bogie/internal/scaffold"
	"github.com/bogie-go/bogie/templates"
)

func TestPlanRootServerRenameMovesLegacyOntoServerGo(t *testing.T) {
	legacy := []byte("legacy server\n")
	ours := map[string][]byte{generate.LegacyRootServerFile: legacy, "keep.go": []byte("k\n")}
	base := map[string][]byte{generate.LegacyRootServerFile: []byte("base\n")}
	theirs := map[string][]byte{generate.RootServerFile: []byte("theirs\n")}

	plan, err := planRootServerRename(ours, base, theirs)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.migrate || !plan.removeLegacy {
		t.Errorf("plan = %+v, want migrate and removeLegacy", plan)
	}
	if _, ok := ours[generate.LegacyRootServerFile]; ok {
		t.Error("legacy path still in ours")
	}
	if !bytes.Equal(ours[generate.RootServerFile], legacy) {
		t.Errorf("ours server.go = %q", ours[generate.RootServerFile])
	}
	if _, ok := base[generate.LegacyRootServerFile]; ok {
		t.Error("legacy path still in base")
	}
	if string(base[generate.RootServerFile]) != "base\n" {
		t.Errorf("base server.go = %q", base[generate.RootServerFile])
	}
}

func TestPlanRootServerRenameRefusesTwoDifferentFiles(t *testing.T) {
	ours := map[string][]byte{
		generate.LegacyRootServerFile: []byte("old\n"),
		generate.RootServerFile:       []byte("new\n"),
	}
	_, err := planRootServerRename(ours, nil, map[string][]byte{generate.RootServerFile: []byte("new\n")})
	if err == nil || !strings.Contains(err.Error(), "both") || !strings.Contains(err.Error(), generate.RootServerFile) {
		t.Fatalf("err = %v, want a refusal naming both files", err)
	}
}

func TestPlanRootServerRenameDropsAnIdenticalLeftover(t *testing.T) {
	same := []byte("same\n")
	ours := map[string][]byte{
		generate.LegacyRootServerFile: same,
		generate.RootServerFile:       append([]byte(nil), same...),
	}
	plan, err := planRootServerRename(ours, map[string][]byte{generate.RootServerFile: same}, map[string][]byte{generate.RootServerFile: same})
	if err != nil {
		t.Fatal(err)
	}
	if plan.migrate || !plan.removeLegacy {
		t.Errorf("plan = %+v, want removeLegacy without migrate", plan)
	}
	if _, ok := ours[generate.LegacyRootServerFile]; ok {
		t.Error("identical leftover still in ours")
	}
}

func TestFinishRootServerRenameWritesAnUntouchedMove(t *testing.T) {
	content := []byte("server\n")
	ours := map[string][]byte{generate.RootServerFile: content}
	theirs := map[string][]byte{generate.RootServerFile: content}
	results := []result{{generate.RootServerFile, opIdentical, nil}}
	got := finishRootServerRename(results, rootServerRename{migrate: true, removeLegacy: true}, ours, theirs)
	byPath := map[string]result{}
	for _, r := range got {
		byPath[r.path] = r
	}
	if byPath[generate.RootServerFile].op != opUpdated || !bytes.Equal(byPath[generate.RootServerFile].content, content) {
		t.Errorf("server.go = %+v, want updated with content", byPath[generate.RootServerFile])
	}
	if byPath[generate.LegacyRootServerFile].op != opRemove {
		t.Errorf("legacy = %+v, want remove", byPath[generate.LegacyRootServerFile])
	}
}

func TestFinishRootServerRenameKeepsLegacyOnConflict(t *testing.T) {
	results := []result{{generate.RootServerFile, opConflict, []byte("<<<<<<<\n")}}
	got := finishRootServerRename(results, rootServerRename{migrate: true, removeLegacy: true}, nil, nil)
	for _, r := range got {
		if r.path == generate.LegacyRootServerFile {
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
	base[generate.LegacyRootServerFile] = append([]byte(nil), theirs[generate.RootServerFile]...)
	delete(base, generate.RootServerFile)

	if ours == nil {
		ours = map[string][]byte{}
		for p, b := range base {
			ours[p] = append([]byte(nil), b...)
		}
	}
	if customize != nil {
		ours[generate.LegacyRootServerFile] = customize(ours[generate.LegacyRootServerFile])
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
	if _, ok := after[generate.LegacyRootServerFile]; ok {
		t.Error("clean migrate left application.go")
	}
	body, ok := after[generate.RootServerFile]
	if !ok {
		t.Fatal("clean migrate did not write server.go")
	}
	if !bytes.Contains(body, []byte("// bogie:controllers")) || !bytes.Contains(body, []byte("type Server struct")) {
		t.Errorf("server.go lost the Server or its marker:\n%s", body)
	}
	var sawRemove bool
	for _, r := range results {
		if r.path == generate.LegacyRootServerFile && r.op == opRemove {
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
	if _, ok := after[generate.LegacyRootServerFile]; ok {
		t.Error("customized migrate left application.go")
	}
	body := after[generate.RootServerFile]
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
	baseServer := append([]byte(nil), theirs[generate.RootServerFile]...)
	// Change the same line on both sides so git merge-file conflicts.
	oursServer := bytes.Replace(baseServer, []byte("type Server struct {"), []byte("type Server struct { // yours"), 1)
	theirs[generate.RootServerFile] = bytes.Replace(baseServer, []byte("type Server struct {"), []byte("type Server struct { // theirs"), 1)

	ours := map[string][]byte{generate.LegacyRootServerFile: oursServer}
	base := map[string][]byte{generate.LegacyRootServerFile: baseServer}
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
		if r.path == generate.RootServerFile && r.op == opConflict {
			conflict = true
			if !bytes.Contains(r.content, []byte("<<<<<<<")) {
				t.Errorf("conflicted server.go lacks markers:\n%s", r.content)
			}
		}
		if r.path == generate.LegacyRootServerFile && r.op == opRemove {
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

// A generated app whose Server was renamed back, as a v1.2.1 app looks,
// still generates a controller into application.go.
func TestChannelWiresALegacyRootServer(t *testing.T) {
	app, _ := channelApp(t)
	if err := os.Rename(
		filepath.Join(app, "app", "controllers", "server.go"),
		filepath.Join(app, "app", "controllers", "application.go"),
	); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := generateIn(app, []string{"channel", "chat"}, &out); err != nil {
		t.Fatalf("g channel: %v\n%s", err, out.String())
	}
	if exists(app, "app/controllers/server.go") {
		t.Error("g channel wrote server.go into a legacy app")
	}
	server := readFile(t, app, "app/controllers/application.go")
	if !strings.Contains(server, "ChatChannel *channels.ChatChannel") {
		t.Errorf("legacy Server was not wired:\n%s", server)
	}
}
