package generate

import (
	"fmt"
)

// Job writes app/jobs/<name>.go, a River job: an Args type with a Kind, a
// Worker with Work, and a test; and the line that registers the worker above
// the bogie:jobs marker. A schedule is not Go: `g job --every` or
// `--interval` adds an entry for the job to config/recurring.yml (see
// AddRecurring), and the file is the same as for a job with none.
func Job(module, name string) ([]File, []Wire, error) {
	if !namePattern.MatchString(name) {
		return nil, nil, fmt.Errorf("%q is not a job name: lowercase letters, digits and underscores", name)
	}
	typ := Camel(name)
	wires := []Wire{{
		File:   "app/jobs/jobs.go",
		Marker: "jobs",
		Line:   fmt.Sprintf("registered += add(workers, &%sWorker{Log: log})", typ),
	}}
	files := []File{
		{Path: "app/jobs/" + name + ".go", Content: jobFile(name, typ)},
		{Path: "app/jobs/" + name + "_test.go", Content: jobTest(module, name, typ)},
	}
	return files, wires, nil
}

// JobWirePrefix is the worker line destroy removes. An app whose job was
// generated with --every before config/recurring.yml also has the line
// JobPeriodicWirePrefix names.
func JobWirePrefix(name string) []Wire {
	return []Wire{{File: "app/jobs/jobs.go", Line: "registered += add(workers, &" + Camel(name) + "Worker{"}}
}

// JobPeriodicWirePrefix is the schedule line bogie before v1.2.1 wrote for
// --every, with a <Name>Periodic function in the job's file. Destroy includes
// it only when the line is present, so such a job is still removed cleanly.
func JobPeriodicWirePrefix(name string) Wire {
	return Wire{File: "app/jobs/jobs.go", Line: "periodic = append(periodic, " + Camel(name) + "Periodic())"}
}

func jobFile(name, typ string) string {
	return fmt.Sprintf(`package jobs

import (
	"context"
	"log/slog"

	"github.com/riverqueue/river"
)

// %[2]sArgs is what a %[1]s job carries. It is stored as JSON in the job row,
// so keep it to ids and small values; the worker loads what it needs.
type %[2]sArgs struct {
	// ID string `+"`"+`json:"id"`+"`"+`
}

// Kind names the job in the database. Never change it once jobs are queued;
// a queued job of the old kind would have no worker.
func (%[2]sArgs) Kind() string { return %[3]q }

// %[2]sWorker does the work. Enqueue one with:
//
//	app.Jobs.Insert(ctx, jobs.%[2]sArgs{}, nil)
//
// Dependencies go here as fields, declared as the smallest interface this
// worker uses, next to the worker, and are passed on the registration line in jobs.go.
type %[2]sWorker struct {
	river.WorkerDefaults[%[2]sArgs]
	Log *slog.Logger
}

// Work runs one job. Return an error to have River retry it with backoff;
// return nil when it is done. ctx is cancelled when the worker drains.
func (w *%[2]sWorker) Work(ctx context.Context, job *river.Job[%[2]sArgs]) error {
	w.Log.InfoContext(ctx, "%[1]s: not implemented yet", "job", job.ID)
	return nil
}
`, name, typ, name)
}

func jobTest(module, name, typ string) string {
	return fmt.Sprintf(`package jobs_test

import (
	"context"
	"io"
	"log/slog"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"%[3]s/app/jobs"
)

var _ = Describe("%[2]sWorker", func() {
	var (
		worker *jobs.%[2]sWorker
		job    *river.Job[jobs.%[2]sArgs]
	)

	Describe("Work", func() {
		Context("with a job and no dependencies", func() {
			BeforeEach(func() {
				worker = &jobs.%[2]sWorker{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
				job = &river.Job[jobs.%[2]sArgs]{JobRow: &rivertype.JobRow{ID: 1}, Args: jobs.%[2]sArgs{}}
			})

			It("succeeds", func() {
				Expect(worker.Work(context.Background(), job)).To(Succeed())
			})
		})
	})
})
`, name, typ, module)
}
