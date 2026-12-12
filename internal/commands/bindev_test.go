package commands

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// goremanApp is "bogie new blog" (jobs or not), not tidied, in a temp dir.
func goremanApp(t *testing.T, args ...string) string {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	if err := New(append([]string{"blog", "--skip-tidy", "--module=example.com/blog"}, args...), io.Discard); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(root, "blog")
	t.Chdir(app)
	return app
}

func TestNewGeneratesProcfileBinDevAndTheTool(t *testing.T) {
	app := goremanApp(t)

	if got := readFile(t, app, "Procfile.dev"); !strings.Contains(got, "\nweb: bogie server\n") || strings.Contains(got, "worker:") {
		t.Errorf("Procfile.dev = %q, want a web process and no worker", got)
	}

	info, err := os.Stat(filepath.Join(app, "bin", "dev"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Errorf("bin/dev mode = %v, want 0755", info.Mode().Perm())
	}
	dev := readFile(t, app, "bin/dev")
	if !strings.HasPrefix(dev, "#!/usr/bin/env bash\n") || !strings.Contains(dev, "\nset -euo pipefail\n") ||
		!strings.Contains(dev, "\nexec go tool goreman -f Procfile.dev -rpc-server=false start \"$@\"\n") {
		t.Errorf("bin/dev is not the goreman wrapper:\n%s", dev)
	}

	gomod := readFile(t, app, "go.mod")
	if !strings.Contains(gomod, "\ttool (") && !strings.Contains(gomod, "tool (") {
		t.Fatalf("go.mod has no tool block:\n%s", gomod)
	}
	_, tools, _ := strings.Cut(gomod, "tool (")
	if !strings.Contains(tools, "\tgithub.com/mattn/goreman\n") || !strings.Contains(gomod, "\tgithub.com/mattn/goreman v") {
		t.Errorf("go.mod does not pin goreman as a tool:\n%s", gomod)
	}

	// A script that is committed: .gitignore lets bin/dev through, as it does
	// bin/ci, though it ignores the rest of bin/.
	if err := exec.Command("git", "init", "-q", app).Run(); err != nil {
		t.Fatal(err)
	}
	for file, ignored := range map[string]bool{"bin/dev": false, "bin/ci": false, "bin/blog": true} {
		out := exec.Command("git", "-C", app, "check-ignore", "-q", file).Run() == nil
		if out != ignored {
			t.Errorf("git check-ignore %s = %v, want %v", file, out, ignored)
		}
	}

	// Development only: the image's build context does not have it, and
	// nothing in the app imports goreman.
	if !strings.Contains("\n"+readFile(t, app, ".dockerignore"), "\nProcfile.dev\n") {
		t.Error(".dockerignore does not exclude Procfile.dev")
	}
	if !strings.Contains("\n"+readFile(t, app, ".dockerignore"), "\nbin/\n") {
		t.Error(".dockerignore does not exclude bin/ (and so bin/dev)")
	}
}

func TestNewJobsProcfileRunsTheWorker(t *testing.T) {
	app := goremanApp(t, "--jobs")
	got := readFile(t, app, "Procfile.dev")
	if !strings.Contains(got, "\nweb: bogie server\nworker: bogie worker\n") {
		t.Errorf("Procfile.dev = %q, want web then worker", got)
	}
}

func TestEnsureWorkerProcessIsIdempotent(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, procfile)
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// No Procfile.dev: nothing to do, and none is made.
	if added, err := ensureWorkerProcess(root); err != nil || added {
		t.Errorf("no Procfile.dev: added = %v, err = %v", added, err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("ensureWorkerProcess made a Procfile.dev")
	}

	// A file with no final newline, and the developer's own process, keeps
	// both; a commented-out worker does not count as one.
	write("# dev\nweb: bogie server\ncss: npm run css\n#worker: bogie worker")
	added, err := ensureWorkerProcess(root)
	if err != nil || !added {
		t.Fatalf("first run: added = %v, err = %v", added, err)
	}
	want := "# dev\nweb: bogie server\ncss: npm run css\n#worker: bogie worker\nworker: bogie worker\n"
	if got := readFile(t, root, procfile); got != want {
		t.Errorf("Procfile.dev = %q, want %q", got, want)
	}

	// Again: nothing changes.
	if added, err := ensureWorkerProcess(root); err != nil || added {
		t.Errorf("second run: added = %v, err = %v", added, err)
	}
	if got := readFile(t, root, procfile); got != want {
		t.Errorf("second run changed Procfile.dev: %q", got)
	}

	// A worker the developer pointed elsewhere is theirs.
	write("web: bogie server\nworker:  ./bin/my-worker\n")
	if added, _ := ensureWorkerProcess(root); added {
		t.Error("added a second worker next to the developer's own")
	}
}

// Jobs turned on later: the Procfile is the developer's, so it is edited, not
// merged: their css line stays, and the worker is added exactly once.
func TestEnableJobsAddsTheWorkerToProcfileDev(t *testing.T) {
	app := newGitApp(t, false)
	path := filepath.Join(app, procfile)
	if err := os.WriteFile(path, []byte(readFile(t, app, procfile)+"css: npm run css\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	commitAll(t, app, "own process")

	var out bytes.Buffer
	if err := enableJobs(app, &out); err != nil {
		t.Fatalf("enableJobs: %v\n%s", err, out.String())
	}
	got := readFile(t, app, procfile)
	if strings.Count(got, "worker: bogie worker\n") != 1 || !strings.Contains(got, "css: npm run css\n") || !strings.Contains(got, "web: bogie server\n") {
		t.Errorf("Procfile.dev = %q, want web, css and one worker", got)
	}
	if !strings.Contains(out.String(), "insert  Procfile.dev: worker: bogie worker") {
		t.Errorf("enableJobs did not report the line:\n%s", out.String())
	}

	// The repair path (g job on a half-wired app) runs wireJobs again.
	commitAll(t, app, "jobs")
	if err := wireJobs(app, io.Discard, nil); err != nil {
		t.Fatal(err)
	}
	if again := readFile(t, app, procfile); again != got {
		t.Errorf("a second wireJobs changed Procfile.dev:\n%s", again)
	}
}

func TestDevArgvSortsFlagsFromProcessNames(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{nil, "go tool goreman -f Procfile.dev -rpc-server=false start"},
		{[]string{"web"}, "go tool goreman -f Procfile.dev -rpc-server=false start web"},
		{[]string{"web", "worker"}, "go tool goreman -f Procfile.dev -rpc-server=false start web worker"},
		// a later flag wins over the default: goreman's flag package takes the last
		{[]string{"-f", "Procfile.other"}, "go tool goreman -f Procfile.dev -rpc-server=false -f Procfile.other start"},
		{[]string{"-p", "9000", "web"}, "go tool goreman -f Procfile.dev -rpc-server=false -p 9000 start web"},
		{[]string{"-b", "6000", "-exit-on-error"}, "go tool goreman -f Procfile.dev -rpc-server=false -b 6000 -exit-on-error start"},
		{[]string{"-rpc-server=true"}, "go tool goreman -f Procfile.dev -rpc-server=false -rpc-server=true start"},
		{[]string{"--f=x", "worker"}, "go tool goreman -f Procfile.dev -rpc-server=false --f=x start worker"},
		{[]string{"--", "-odd"}, "go tool goreman -f Procfile.dev -rpc-server=false start -odd"},
	}
	for _, c := range cases {
		if got := strings.Join(devArgv(c.args), " "); got != c.want {
			t.Errorf("devArgv(%v) = %q, want %q", c.args, got, c.want)
		}
	}
	steps, err := plan("dev", []string{"web"})
	if err != nil || joined(steps) != "go tool goreman -f Procfile.dev -rpc-server=false start web" {
		t.Errorf("plan(dev) = %q, %v", joined(steps), err)
	}
}

// fakeGo puts a "go" first on PATH that writes its working directory and
// arguments to a file, so Proxy can be seen to run what it plans, where it
// plans to.
func fakeGo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "go.log")
	script := "#!/bin/sh\n{ pwd; echo \"$*\"; } > " + log + "\n"
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

func TestBogieDevRunsGoremanFromTheAppRoot(t *testing.T) {
	app := goremanApp(t, "--jobs")
	log := fakeGo(t)
	// From a subdirectory, as every command can be.
	sub := filepath.Join(app, "app", "controllers")
	t.Chdir(sub)

	if err := Proxy("dev", []string{"worker"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("go was not run: %v", err)
	}
	cwd, args, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	want, _ := filepath.EvalSymlinks(app)
	if got, _ := filepath.EvalSymlinks(cwd); got != want {
		t.Errorf("ran in %s, want the app root %s", got, want)
	}
	if args != "tool goreman -f Procfile.dev -rpc-server=false start worker" {
		t.Errorf("go %s", args)
	}
}

func TestBogieDevSaysWhatIsMissing(t *testing.T) {
	app := goremanApp(t)
	log := fakeGo(t)

	if err := os.Remove(filepath.Join(app, procfile)); err != nil {
		t.Fatal(err)
	}
	err := Proxy("dev", nil, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "app:update") || !strings.Contains(err.Error(), procfile) {
		t.Errorf("no Procfile.dev: err = %v, want it to name app:update", err)
	}
	// -f names another file, so the missing default is no objection.
	if err := Proxy("dev", []string{"-f", "Procfile.other"}, io.Discard); err != nil {
		t.Errorf("dev -f: %v", err)
	}
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(app, procfile), []byte("web: bogie server\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dropGoremanTool(t, app)
	err = Proxy("dev", nil, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "go get -tool "+goremanModule) {
		t.Errorf("no tool: err = %v, want the go get -tool line", err)
	}
	if _, statErr := os.Stat(log); statErr == nil {
		t.Error("go ran although the tool is not pinned")
	}
	// --help is a question, not a start.
	if err := Proxy("dev", []string{"-h"}, io.Discard); err != nil {
		t.Errorf("dev -h: %v", err)
	}
}

func TestDoctorChecksGoremanWhereThereIsAProcfile(t *testing.T) {
	app := goremanApp(t)
	run := func() string {
		var out bytes.Buffer
		_ = Doctor(nil, &out)
		return out.String()
	}
	if got := run(); !strings.Contains(got, "ok  tool goreman") {
		t.Errorf("doctor on a fresh app:\n%s", got)
	}

	dropGoremanTool(t, app)
	if got := run(); !strings.Contains(got, "FAIL  tool goreman") {
		t.Errorf("doctor with the tool gone:\n%s", got)
	}

	// An app that dropped its Procfile is not nagged about the tool.
	if err := os.Remove(filepath.Join(app, procfile)); err != nil {
		t.Fatal(err)
	}
	if got := run(); strings.Contains(got, "tool goreman") {
		t.Errorf("doctor asked for goreman with no Procfile.dev:\n%s", got)
	}
}

// app:update from an app made before bin/dev: the two files are created, go.mod
// is not merged (the tool arrives through go get -tool), .dockerignore picks up
// its one line, and nothing conflicts. The base is the current templates minus
// what this change added: that is what v1.0.0 through v1.1.x generated.
func TestUpdateFromBeforeBinDevMergesCleanly(t *testing.T) {
	for _, jobs := range []bool{false, true} {
		var app string
		if jobs {
			app = goremanApp(t, "--jobs")
		} else {
			app = goremanApp(t)
		}
		theirs, err := readTree(app)
		if err != nil {
			t.Fatal(err)
		}
		ours := map[string][]byte{}
		for p, b := range theirs {
			ours[p] = b
		}
		for _, p := range []string{"Procfile.dev", "bin/dev"} {
			delete(ours, p)
		}
		ours[".dockerignore"] = bytes.Replace(ours[".dockerignore"], []byte("Procfile.dev\n"), nil, 1)
		base := map[string][]byte{}
		for p, b := range ours {
			base[p] = b
		}
		// The developer has edited a file the update does not touch, and one it does.
		ours["README.md"] = append(append([]byte(nil), ours["README.md"]...), "\nmine\n"...)
		ours[".dockerignore"] = append(append([]byte(nil), ours[".dockerignore"]...), "my-extra/\n"...)

		results, err := merge(ours, base, theirs, "v1.0.0", "v1.2.0")
		if err != nil {
			t.Fatal(err)
		}
		ops := map[string]op{}
		for _, r := range results {
			ops[r.path] = r.op
			if r.op == opConflict {
				t.Errorf("jobs=%v: %s conflicts", jobs, r.path)
			}
		}
		if ops["Procfile.dev"] != opCreate || ops["bin/dev"] != opCreate {
			t.Errorf("jobs=%v: Procfile.dev = %v, bin/dev = %v, want both created", jobs, ops["Procfile.dev"], ops["bin/dev"])
		}
		if ops[".dockerignore"] != opMerged {
			t.Errorf("jobs=%v: .dockerignore = %v, want merged", jobs, ops[".dockerignore"])
		}
		for _, r := range results {
			if r.path == ".dockerignore" && (!strings.Contains(string(r.content), "Procfile.dev\n") || !strings.Contains(string(r.content), "my-extra/\n")) {
				t.Errorf("jobs=%v: merged .dockerignore lost a line:\n%s", jobs, r.content)
			}
			if r.path == "Procfile.dev" && jobs != strings.Contains(string(r.content), "worker: bogie worker") {
				t.Errorf("jobs=%v: Procfile.dev = %q", jobs, r.content)
			}
		}
	}
}

// The tool is what tidy cannot add, so app:update names it.
func TestMissingToolsNamesGoremanForAnOlderApp(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module blog\n\ngo 1.26.0\n\ntool (\n\tgithub.com/air-verse/air\n)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := goremanApp(t)
	theirs, err := os.ReadFile(filepath.Join(app, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	got := missingTools(theirs, root)
	has := false
	for _, g := range got {
		if g == goremanModule {
			has = true
		}
	}
	if !has {
		t.Errorf("missingTools = %v, want it to include %s", got, goremanModule)
	}
}

// dropGoremanTool takes the tool directive line out and leaves the require
// line, which is how go.mod looks when someone removes only the tool.
func dropGoremanTool(t *testing.T, app string) {
	t.Helper()
	gomod := readFile(t, app, "go.mod")
	dropped := strings.Replace(gomod, "\tgithub.com/mattn/goreman\n", "", 1)
	if dropped == gomod || !strings.Contains(dropped, "github.com/mattn/goreman v") {
		t.Fatalf("go.mod is not shaped as the test expects:\n%s", gomod)
	}
	if err := os.WriteFile(filepath.Join(app, "go.mod"), []byte(dropped), 0o644); err != nil {
		t.Fatal(err)
	}
}
