package commands

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// jobsGo is the registration file a current --jobs app has: a periodic slice
// for --every to append to, and the marker the generator inserts above.
const jobsGo = "package jobs\n" +
	"\n" +
	"import (\n" +
	"\t\"log/slog\"\n" +
	"\n" +
	"\t\"github.com/riverqueue/river\"\n" +
	")\n" +
	"\n" +
	"func Workers(log *slog.Logger) (*river.Workers, []*river.PeriodicJob, bool) {\n" +
	"\tworkers := river.NewWorkers()\n" +
	"\tvar periodic []*river.PeriodicJob\n" +
	"\tregistered := 0\n" +
	"\t// bogie:jobs\n" +
	"\treturn workers, periodic, registered > 0\n" +
	"}\n" +
	"\n" +
	"func add[T river.JobArgs](workers *river.Workers, worker river.Worker[T]) int {\n" +
	"\triver.AddWorker(workers, worker)\n" +
	"\treturn 1\n" +
	"}\n"

func jobsFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, root, "go.mod", "module example.com/blog\n\ngo 1.25.0\n")
	writeFile(t, root, Marker, "bogie = \"dev\"\nname = \"blog\"\nmodule = \"example.com/blog\"\njobs = true\n")
	writeFile(t, root, "app/jobs/jobs.go", jobsGo)
	return root
}

func treeBytes(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		out[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// recurringYml is the file a current --jobs app starts with: production:
// and commented examples.
const recurringYml = "# header\nproduction:\n  # daily_digest:\n  #   cron: \"0 9 * * *\"\n"

// scheduledFixture is jobsFixture with what reads config/recurring.yml.
func scheduledFixture(t *testing.T) string {
	t.Helper()
	root := jobsFixture(t)
	writeFile(t, root, "app/jobs/recurring.go", "package jobs\n\nimport (\n\t_ \"github.com/robfig/cron/v3\"\n\t_ \"gopkg.in/yaml.v3\"\n)\n")
	writeFile(t, root, "config/recurring.yml", recurringYml)
	return root
}

// A scheduled job is one worker line in jobs.go, like any other, and an
// entry under production: in config/recurring.yml; destroy takes the files,
// the line and every entry for it back out. go get adds the modules
// recurring.go imports, which the fixture's go.mod lacks.
func TestScheduledJobGenerateAndDestroy(t *testing.T) {
	root := scheduledFixture(t)
	var out bytes.Buffer
	// A plain job stays registered when the scheduled one is removed.
	if err := generateIn(root, []string{"job", "send_welcome"}, &out); err != nil {
		t.Fatalf("generate send_welcome: %v\n%s", err, out.String())
	}
	out.Reset()
	if err := generateIn(root, []string{"job", "daily_digest", "--every", "0 9 * * *"}, &out); err != nil {
		t.Fatalf("generate: %v\n%s", err, out.String())
	}
	if err := generateIn(root, []string{"job", "cleanup_sessions", "--interval", "15m"}, &out); err != nil {
		t.Fatalf("generate --interval: %v\n%s", err, out.String())
	}
	jobs := readFile(t, root, "app/jobs/jobs.go")
	if !strings.Contains(jobs, "registered += add(workers, &DailyDigestWorker{Log: log})") {
		t.Errorf("jobs.go lacks the worker:\n%s", jobs)
	}
	if strings.Contains(jobs, "periodic = append") {
		t.Errorf("jobs.go gained a schedule in Go:\n%s", jobs)
	}
	if src := readFile(t, root, "app/jobs/daily_digest.go"); strings.Contains(src, "Periodic") || strings.Contains(src, "robfig/cron") {
		t.Errorf("daily_digest.go is not a plain job:\n%s", src)
	}
	want := recurringYml + "  daily_digest:\n    cron: \"0 9 * * *\"\n  cleanup_sessions:\n    interval: 15m\n"
	if got := readFile(t, root, "config/recurring.yml"); got != want {
		t.Errorf("config/recurring.yml:\n%s\nwant:\n%s", got, want)
	}
	mod := readFile(t, root, "go.mod")
	for _, m := range []string{"github.com/robfig/cron/v3", "gopkg.in/yaml.v3"} {
		if !strings.Contains(mod, m) {
			t.Errorf("go.mod did not gain %s:\n%s", m, mod)
		}
	}
	for _, want := range []string{"create  app/jobs/daily_digest.go", "insert  config/recurring.yml: production.daily_digest", "insert  config/recurring.yml: production.cleanup_sessions"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	// The same schedule again changes nothing.
	out.Reset()
	if err := generateIn(root, []string{"job", "daily_digest", "--every", "0 9 * * *"}, &out); err != nil {
		t.Fatalf("generate again: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "identical  config/recurring.yml: production.daily_digest") {
		t.Errorf("second run:\n%s", out.String())
	}

	out.Reset()
	if err := destroyIn(root, []string{"job", "daily_digest"}, &out); err != nil {
		t.Fatalf("destroy: %v\n%s", err, out.String())
	}
	for _, f := range []string{"app/jobs/daily_digest.go", "app/jobs/daily_digest_test.go"} {
		if _, err := os.Stat(filepath.Join(root, f)); err == nil {
			t.Errorf("%s survived destroy", f)
		}
	}
	jobs = readFile(t, root, "app/jobs/jobs.go")
	if strings.Contains(jobs, "DailyDigest") {
		t.Errorf("registration survived destroy:\n%s", jobs)
	}
	if !strings.Contains(jobs, "registered += add(workers, &SendWelcomeWorker{Log: log})") {
		t.Errorf("destroy removed the other job:\n%s", jobs)
	}
	want = recurringYml + "  cleanup_sessions:\n    interval: 15m\n"
	if got := readFile(t, root, "config/recurring.yml"); got != want {
		t.Errorf("config/recurring.yml after destroy:\n%s", got)
	}
	if !strings.Contains(out.String(), "remove  config/recurring.yml: production.daily_digest") || strings.Contains(out.String(), "absent") {
		t.Errorf("destroy output:\n%s", out.String())
	}
}

// An app generated before v1.2.1 has jobs with a schedule in Go: a
// <Name>Periodic function and a periodic = append line. Destroy still takes
// that line out.
func TestDestroyRemovesALegacyPeriodicLine(t *testing.T) {
	root := jobsFixture(t)
	writeFile(t, root, "app/jobs/jobs.go", strings.Replace(jobsGo, "\t// bogie:jobs\n",
		"\tregistered += add(workers, &DailyDigestWorker{Log: log})\n\tperiodic = append(periodic, DailyDigestPeriodic())\n\t// bogie:jobs\n", 1))
	writeFile(t, root, "app/jobs/daily_digest.go", "package jobs\n")
	var out bytes.Buffer
	if err := destroyIn(root, []string{"job", "daily_digest"}, &out); err != nil {
		t.Fatalf("destroy: %v\n%s", err, out.String())
	}
	if jobs := readFile(t, root, "app/jobs/jobs.go"); jobs != jobsGo {
		t.Errorf("jobs.go after destroy:\n%s", jobs)
	}
}

// Without a schedule the registration is the one worker line, nothing goes
// into config/recurring.yml, and destroy does not mention a schedule.
func TestJobWithoutScheduleIsUnchanged(t *testing.T) {
	root := scheduledFixture(t)
	var out bytes.Buffer
	if err := generateIn(root, []string{"job", "send_welcome"}, &out); err != nil {
		t.Fatalf("generate: %v\n%s", err, out.String())
	}
	if strings.Contains(readFile(t, root, "app/jobs/jobs.go"), "periodic = append") {
		t.Error("a plain job registered a schedule")
	}
	if readFile(t, root, "config/recurring.yml") != recurringYml {
		t.Error("a plain job changed config/recurring.yml")
	}
	out.Reset()
	if err := destroyIn(root, []string{"job", "send_welcome"}, &out); err != nil {
		t.Fatalf("destroy: %v\n%s", err, out.String())
	}
	if strings.Contains(out.String(), "periodic") || strings.Contains(out.String(), "recurring") {
		t.Errorf("destroy of a plain job mentioned a schedule:\n%s", out.String())
	}
}

// --pretend writes nothing: not the job, not the registration, not the
// entry, not a module, and not the River wiring a first job would add.
func TestJobEveryPretendWritesNothing(t *testing.T) {
	t.Run("no jobs yet", func(t *testing.T) {
		root := t.TempDir()
		writeFile(t, root, "go.mod", "module example.com/blog\n\ngo 1.25.0\n")
		writeFile(t, root, Marker, "bogie = \"v0.0.0\"\nname = \"blog\"\nmodule = \"example.com/blog\"\n")
		before := treeBytes(t, root)
		var out bytes.Buffer
		if err := generateIn(root, []string{"job", "daily_digest", "--every", "0 9 * * *", "--pretend"}, &out); err != nil {
			t.Fatal(err)
		}
		if diff := treeDiff(before, treeBytes(t, root)); diff != "" {
			t.Errorf("--pretend wrote files:\n%s", diff)
		}
		for _, want := range []string{
			"--jobs would be added first",
			"create  app/jobs/daily_digest.go",
			"insert  config/recurring.yml: production.daily_digest",
		} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("output lacks %q:\n%s", want, out.String())
			}
		}
		if strings.Contains(out.String(), "go get") {
			t.Errorf("--pretend ran go get:\n%s", out.String())
		}
	})

	t.Run("jobs already there", func(t *testing.T) {
		root := scheduledFixture(t)
		before := treeBytes(t, root)
		var out bytes.Buffer
		if err := generateIn(root, []string{"job", "cleanup_sessions", "--pretend", "--interval", "15m"}, &out); err != nil {
			t.Fatal(err)
		}
		if diff := treeDiff(before, treeBytes(t, root)); diff != "" {
			t.Errorf("--pretend changed files:\n%s", diff)
		}
		if !strings.Contains(out.String(), "insert  config/recurring.yml: production.cleanup_sessions") {
			t.Errorf("output:\n%s", out.String())
		}
	})
}

func TestJobScheduleRefusesWhatItCannotRegister(t *testing.T) {
	root := scheduledFixture(t)
	before := treeBytes(t, root)
	var out bytes.Buffer
	for _, args := range [][]string{
		{"controller", "posts", "index", "--every", "0 9 * * *"},
		{"controller", "posts", "index", "--interval", "15m"},
	} {
		if err := generateIn(root, args, &out); err == nil || !strings.Contains(err.Error(), "is for job") {
			t.Fatalf("%v: %v", args, err)
		}
	}
	// Bad or conflicting schedules are refused before anything is written.
	for _, args := range [][]string{
		{"job", "daily_digest", "--every", "not a cron"},
		{"job", "daily_digest", "--interval", "soon"},
		{"job", "daily_digest", "--interval", "0s"},
		{"job", "daily_digest", "--every", "0 9 * * *", "--interval", "15m"},
	} {
		if err := generateIn(root, args, &out); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
	if diff := treeDiff(before, treeBytes(t, root)); diff != "" {
		t.Errorf("a refused schedule wrote files:\n%s", diff)
	}
	// An entry of that name with another schedule is the developer's.
	writeFile(t, root, "config/recurring.yml", recurringYml+"  daily_digest:\n    interval: 1h\n")
	before = treeBytes(t, root)
	if err := generateIn(root, []string{"job", "daily_digest", "--every", "0 9 * * *"}, &out); err == nil || !strings.Contains(err.Error(), "differently") {
		t.Fatalf("conflicting entry: %v", err)
	}
	if diff := treeDiff(before, treeBytes(t, root)); diff != "" {
		t.Errorf("a conflicting entry wrote files:\n%s", diff)
	}
	// An app from before config/recurring.yml has nothing that reads it.
	if err := os.Remove(filepath.Join(root, "app/jobs/recurring.go")); err != nil {
		t.Fatal(err)
	}
	before = treeBytes(t, root)
	err := generateIn(root, []string{"job", "weekly_digest", "--every", "0 8 * * 1"}, &out)
	if err == nil || !strings.Contains(err.Error(), "app:update") {
		t.Fatalf("no recurring.go: %v", err)
	}
	if diff := treeDiff(before, treeBytes(t, root)); diff != "" {
		t.Errorf("a refused --every wrote files:\n%s", diff)
	}
}

func treeDiff(before, after map[string]string) string {
	var b strings.Builder
	seen := map[string]bool{}
	for path, body := range after {
		seen[path] = true
		if prev, ok := before[path]; !ok {
			b.WriteString("added " + path + "\n")
		} else if prev != body {
			b.WriteString("changed " + path + "\n")
		}
	}
	for path := range before {
		if !seen[path] {
			b.WriteString("removed " + path + "\n")
		}
	}
	return b.String()
}

// The scheduled job has to compile and pass its tests in a real app, with
// config/recurring.yml read by the generated app/jobs/recurring.go; a typo
// in any environment's section fails those tests; and destroy leaves the app
// compiling with the entry gone. The worker boot lives in bin/ci, which has
// the database.
func TestScheduledJobAppBuildsThenDestroyRemovesIt(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	var out bytes.Buffer
	if err := New([]string{"blog", "--jobs", "--module=example.com/blog"}, &out); err != nil {
		t.Fatalf("new: %v\n%s", err, out.String())
	}
	app := filepath.Join(root, "blog")
	out.Reset()
	if err := generateIn(app, []string{"job", "daily_digest", "--every", "0 9 * * *"}, &out); err != nil {
		t.Fatalf("generate: %v\n%s", err, out.String())
	}
	if err := generateIn(app, []string{"job", "cleanup_sessions", "--interval", "15m"}, &out); err != nil {
		t.Fatalf("generate --interval: %v\n%s", err, out.String())
	}
	t.Logf("generator output:\n%s", out.String())
	if body := readFile(t, app, "app/application.go"); !strings.Contains(body, "PeriodicJobs: periodic") || !strings.Contains(body, "jobs.LoadRecurring(") {
		t.Fatalf("app/application.go does not load config/recurring.yml into River:\n%s", body)
	}
	if body := readFile(t, app, "config/recurring.yml"); !strings.Contains(body, "  daily_digest:\n    cron: \"0 9 * * *\"\n") || !strings.Contains(body, "  cleanup_sessions:\n    interval: 15m\n") {
		t.Fatalf("config/recurring.yml:\n%s", body)
	}
	if err := goCmd(app, "build", "./..."); err != nil {
		t.Fatalf("build: %v", err)
	}
	if dirty := gofmtDirty(app); dirty != "" {
		t.Fatalf("generated Go is not gofmt-clean:\n%s", dirty)
	}
	if err := goCmd(app, "test", "./app/jobs"); err != nil {
		t.Fatalf("app/jobs tests: %v", err)
	}
	// A typo under development: (not the running test env) still fails.
	good := readFile(t, app, "config/recurring.yml")
	writeFile(t, app, "config/recurring.yml", good+"development:\n  daily_digets:\n    interval: 1m\n")
	if err := goCmd(app, "test", "./app/jobs"); err == nil {
		t.Fatal("app/jobs tests passed with an unregistered job in config/recurring.yml")
	}
	writeFile(t, app, "config/recurring.yml", good)

	out.Reset()
	for _, job := range []string{"daily_digest", "cleanup_sessions"} {
		if err := destroyIn(app, []string{"job", job}, &out); err != nil {
			t.Fatalf("destroy: %v\n%s", err, out.String())
		}
	}
	if _, err := os.Stat(filepath.Join(app, "app/jobs/daily_digest.go")); err == nil {
		t.Fatal("daily_digest.go survived destroy")
	}
	if body := readFile(t, app, "config/recurring.yml"); strings.Contains(body, "  daily_digest:\n    cron") || strings.Contains(body, "cleanup_sessions:\n    interval") {
		t.Fatalf("entries survived destroy:\n%s", body)
	}
	if err := goCmd(app, "build", "./..."); err != nil {
		t.Fatalf("build after destroy: %v", err)
	}
	if err := goCmd(app, "test", "./app/jobs"); err != nil {
		t.Fatalf("app/jobs tests after destroy: %v", err)
	}
}

func gofmtDirty(dir string) string {
	cmd := exec.Command("gofmt", "-l", ".")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return err.Error() + "\n" + string(out)
	}
	return string(out)
}

func goCmd(dir string, args ...string) error {
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return &goCmdError{err: err, out: out}
	}
	return nil
}

type goCmdError struct {
	err error
	out []byte
}

func (e *goCmdError) Error() string {
	return e.err.Error() + "\n" + string(e.out)
}
