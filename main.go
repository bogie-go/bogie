// Command bogie scaffolds a Go API service.
//
// The tool renders templates and shells out. It is never imported by the app
// it generates: after `bogie new`, the code is the user's.
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/bogie-go/bogie/internal/commands"
)

const usage = `Usage: bogie <command> [arguments]

Tasks use a colon (db:migrate); the rest are plain words.

  new NAME                 generate a new service in ./NAME

Inside an app (found by its bogie.toml, from any subdirectory):
  generate, g GENERATOR    scaffold | model | migration | controller | service | policy | seed | script | job | channel | authentication   (bogie g -h)
  destroy, d GENERATOR     remove what generate made, registration included
  doctor                   markers, pinned tools, layout: all intact?
  recipe, r                add, remove, update, list, info: third-party recipes   (bogie r -h)
  model:sync [TABLE]       bring models, queries and store in line with the schema
  app:update               move the app to this Bogie's layout: a three-way merge
  server, s                run it; migrates at boot, reloads on save
  worker                   work the job queue (apps made with --jobs)
  dev                      server (and worker) together, from Procfile.dev: bin/dev
  routes                   every mounted route, method and path
  console, c               a Go prompt with the app loaded: ctx, s (the store), models
  runner FILE.go           run a Go file against the app: the same names, compiled
  test, t [PKGS]           go test -race -cover ./...
  lint                     gofmt, vet, golangci-lint
  ci                       every check, locally, then sign off (bin/ci)

  db:create  db:drop  db:prepare  db:reset  db:seed  db:status
  db:migrate  db:migrate:status  db:migrate:redo  db:rollback  db:version
  credentials:edit  credentials:show  credentials:get   [-e ENVIRONMENT]

  version                  print the version
  help                     this text

The app's own binary spells these with spaces (` + "`blog db prepare`" + `), and
that form works here too: bogie db prepare, bogie db status, bogie migrate status.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}

	command := commands.Expand(os.Args[1])

	var err error
	switch command {
	case "new":
		err = commands.New(os.Args[2:], os.Stdout)
	case "generate":
		err = commands.Generate(os.Args[2:], os.Stdout)
	case "destroy":
		err = commands.Destroy(os.Args[2:], os.Stdout)
	case "doctor":
		err = commands.Doctor(os.Args[2:], os.Stdout)
	case "recipe":
		err = commands.Recipe(os.Args[2:], os.Stdout)
	case "model:sync":
		err = commands.ModelSync(os.Args[2:], os.Stdout)
	case "app:update":
		err = commands.Update(os.Args[2:], os.Stdout)
	case "console":
		err = commands.Console(os.Args[2:], os.Stdout)
	case "runner":
		err = commands.Runner(os.Args[2:], os.Stdout)
	case "server", "worker", "dev", "routes", "test", "lint", "ci", "migrate", "credentials":
		err = commands.Proxy(command, os.Args[2:], os.Stdout)
	case "db":
		// `bogie db status` is the space spelling of db:status. The app's
		// binary has no status subcommand; the tool answers it itself.
		if len(os.Args) > 2 && os.Args[2] == "status" {
			err = commands.DBStatus(os.Args[3:], os.Stdout)
			break
		}
		err = commands.Proxy(command, os.Args[2:], os.Stdout)
	case "db:status":
		err = commands.DBStatus(os.Args[2:], os.Stdout)
	case "db:create", "db:drop", "db:prepare", "db:setup", "db:reset", "db:seed",
		"db:migrate", "db:migrate:status", "db:migrate:redo", "db:rollback", "db:version",
		"credentials:edit", "credentials:show", "credentials:get":
		err = commands.Proxy(command, os.Args[2:], os.Stdout)
	case "version":
		fmt.Println(commands.Version())
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		// A colon means a task; let the proxy name the nearest
		// one rather than printing the whole usage.
		if strings.Contains(command, ":") {
			err = commands.Proxy(command, os.Args[2:], os.Stdout)
			break
		}
		fmt.Fprintf(os.Stderr, "bogie: unknown command %q\n\n%s", command, usage)
		os.Exit(2)
	}
	var exit *commands.ExitError
	if errors.As(err, &exit) {
		// The app already said what went wrong; repeat only its status.
		os.Exit(exit.Code)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "bogie:", err)
		os.Exit(1)
	}
}
