# Status

Where Bogie stands, for whoever picks it up next, on whatever machine. Updated
2026-12-24, after v1.2.3 (see "v1.0.0" below). `docs/DESIGN.md` is the design and the reasoning; this file is the
state.

## Milestones

| Milestone | State |
| --- | --- |
| M0 decide | done, except: edit the launch essay (see Loose ends). `bogie-go.com` registered 2026-10-03 |
| M1 skeleton: `new`, database, credentials, seeds, `bin/ci` | **done** |
| M2 generators: `g`/`d` for migration, model, controller, service, job; markers; `doctor`; golden and marker-removal tests; `--jobs` with River | **done**; `g`/`d seed` added 2026-10-16, replacing versioned goose seeds with plain Go (DESIGN.md §4.1) |
| M3 agent layer: fuller `AGENTS.md`, a test that catches an unregistered controller | **done** 2026-10-03: `g scaffold`, `doctor` as the registration check, and `AGENTS.md` with recipes for a dependency, a query, tests and troubleshooting |
| M4 dogfood: regenerate kchat's skeleton and diff | **done** 2026-10-03; found the Dockerfile and Kamal config missing, added them |
| M5 publish: version from the git tag, first release, launch | **v0.1.0 tagged 2026-10-03**. No Homebrew tap, decided the same day: `go install` is the one install. The launch essay remains |
| M6 `app:update`: three-way merge against the version in `bogie.toml` | **done** 2026-10-03; tested across two of the day's commits |
| `model:sync` and `:null`: follow a hand-written migration into the model, queries, store and factory | **done** 2026-10-29, v0.6.0 (2026-10-30), fixed in v0.6.1; DESIGN §5b |
| Authorization, status and schedules: `g policy`, `g scaffold --policy`, the token `role` claim and `MintFor`, `db:status`, `g job --every` | **done**, v0.7.0 (2026-11-13) |
| v1.0.0: the first stable release and the 1.x compatibility promise | **v1.0.0 tagged 2026-11-14**: #41, #42 and #43 merged 2026-11-13; release notes in `docs/release-notes/v1.0.0.md` |
| WebSocket channels: `bogie g channel` / `d channel`, a Hub and a Postgres LISTEN/NOTIFY `Broadcaster` (#58 Stage 1) | **done** 2026-12-12 (#62), **v1.2.0 tagged 2026-12-12**, notes in `docs/release-notes/v1.2.0.md`; DESIGN §12.15. Stage 2 (Action Cable / Turbo Streams at `/cable`) is next |
| Recurring jobs in Rails 8-style `config/recurring.yml`, environment-keyed (issue #65) | **done** 2026-12-13 (#66), **v1.2.1 tagged 2026-12-13**, notes in `docs/release-notes/v1.2.1.md`; DESIGN §6b |
| Default `secret_key_base` seeded on `bogie new` and new credentials files (`bogie-go/credentials` v1.6.1), optional `Config.SecretKeyBase` | **done** 2026-12-24 (#78, credentials#1), **v1.2.3 tagged 2026-12-24**, notes in `docs/release-notes/v1.2.3.md` |
| Root `Server` file renamed from `app/controllers/application.go` to `app/controllers/server.go`, with the `bogie app:update` migration | **done** 2026-12-23 (#76), **v1.2.2 tagged 2026-12-23**, notes in `docs/release-notes/v1.2.2.md`; DESIGN §5a |
| `bin/dev`, `Procfile.dev` and `bogie dev` on goreman (issue #63) | **done** 2026-12-12 (#64), **v1.2.0 tagged 2026-12-12**; DESIGN §12.13 |
| `bogie console` and `bogie runner`: the store at a prompt, and a compiled fallback | **built** 2026-12-10, issue #48, PR #49; **v1.1.0 tagged 2026-12-11**, notes in `docs/release-notes/v1.1.0.md`; SQL query logging in the console is v1.1.1 (2026-12-11, #55, notes in `docs/release-notes/v1.1.1.md`); DESIGN §12.14. A shared `app.Boot`, yaegi v0.16.3 behind an `Evaluator`, a dev-only host module under `.bogie/` (also pins the line editor); quiet start, `blog(dev):001>` prompt and `help`; line editing, history and colors at a terminal, `script/` and `bogie g script` for runner scripts |

## What works today

Install: `go install github.com/bogie-go/bogie@latest` for the newest tag,
`@main` for main, `go install .` from a clone. First release: v0.1.0,
2026-10-03; latest: v1.2.3, 2026-12-24.

    bogie new NAME [--module=PATH] [--id=bigint|uuid] [--jobs]
                                                 NAME: lowercase letters, digits,
                                                 _ and -, starting with a letter
                                                 (hyphens become _ in env vars and
                                                 database names)
                                                 an empty service: it
                                                 builds, migrates, reads its credentials,
                                                 serves /healthz and passes its own bin/ci
    bogie dev | bin/dev                          server and worker (--jobs) together from
                                                 Procfile.dev, with goreman (go tool, pinned
                                                 in the app's go.mod, development only);
                                                 Ctrl-C stops them all; bogie dev web starts one
    bogie s | server, t | test, lint, ci, worker
                                                 server and worker rebuild and restart
                                                 on save in development (Air, .air.toml);
                                                 production runs the compiled binary
    bogie c | console [--echo] [--sql|--no-sql]  a Go prompt on yaegi v0.16.3 with ctx, s
                                                 (the store), models, q, db loaded; the
                                                 SQL that runs is printed to stderr at a
                                                 terminal (--sql piped, sql off at the
                                                 prompt, args redacted in production); piped
                                                 lines run as a script (exit 1 if one
                                                 failed). At a terminal: history, emacs
                                                 keys, colors. Dev-only host in .bogie/console
    bogie runner FILE.go [args]                  the same boot and names, compiled with
                                                 go run: real Go, so generics work.
                                                 Keep scripts in script/ (bogie g script)
    bogie db:prepare db:migrate db:rollback db:migrate:status db:migrate:redo
          db:reset db:seed db:create db:drop db:version
    bogie db:status [-h]                         read-only, in the tool itself: host,
                                                 port, database, Postgres version, the
                                                 latest migration and how many are
                                                 pending, the table count; a failed
                                                 connection keeps the driver's error
                                                 and adds a one-line hint
    bogie credentials:edit [-e production] | credentials:show | credentials:get
    bogie g model comment body:text post:references   migration, queries, domain type,
                                                      store methods, store test; runs sqlc
    bogie g scaffold post title:string body:text      the model, app/views/posts.go and a
                                                      PostsController with real handlers over
                                                      the store, registered; no service layer
                                                      --only index,show writes just those;
                                                      admin/posts is the model admin_post
                                                      with its controller in the namespace
    bogie g scaffold_controller admin/categories      the HTTP half over an existing model,
                                                      mounted in a namespace; attributes read
                                                      from app/models; --only too
    bogie g migration add_slug_to_posts slug:string:uniq
    bogie g controller comments index show create     one file, a <Name>Controller type with
                                                      its routes and actions, a test, and the
                                                      three registration lines
    bogie g controller admin/reports index show       the same inside a namespace package,
                                                      written and registered on first use
    bogie g service publish_post
    bogie g job send_welcome                          on an app with no jobs,
                                                      adds River first (as if
                                                      --jobs had been passed
                                                      to new), merged in the
                                                      same way as app:update
    bogie g job daily_digest --every "0 9 * * *"      the same, scheduled under
    bogie g job cleanup_sessions --interval 15m       production: in
                                                      config/recurring.yml
                                                      (RunOnStart off); bogie d
                                                      job removes the entry
    bogie g policy post                           app/policies/post_policy.go: CanIndex,
                                                      CanShow, CanCreate, CanUpdate, CanDestroy
                                                      over an actor and *models.Post, a table
                                                      spec, and a service that checks the policy.
                                                      Defaults deny except what the actor owns
    bogie g scaffold post title:string --policy      the same, wired: the controller calls the
                                                      service and maps a denial to 403. Needs
                                                      `g authentication token` first; adds user_id
    bogie g authentication secret|token|api_key       a middleware on a route group, its config
                                                      keys wired and a development secret written
                                                      to the credentials; api_key adds a table
                                                      and `bogie api_keys:create NAME`
    bogie g config smtp address:req port:int=1025 ... a group of the credentials file: a typed
                                                      struct in config/smtp.go, registered in
                                                      config.go, with development credentials;
                                                      run again to add keys; hello=world makes a
                                                      flat top-level key. Top-level entries are kept
                                                      alphabetical, a group's own keys as typed.
                                                      smtp.address is SMTP_ADDRESS (no app prefix)
    bogie g channel chat                              app/channels/chat_channel.go, a WebSocket
                                                      endpoint at /ws/chat?room=..., registered;
                                                      the first channel adds app/channels (a Hub,
                                                      a Broadcaster over Postgres LISTEN/NOTIFY so
                                                      every server's clients get each message, an
                                                      in-memory one for tests) and
                                                      coder/websocket; d channel keeps app/channels
    bogie g seed demo_posts                           db/seeds/demo_posts.go, registered above
                                                      // bogie:seeds; db seed re-runs every seed,
                                                      so each one is written to run twice safely
    bogie g script NAME                               script/<name>.go (//go:build ignore) for
                                                      bogie runner; nothing to register
    bogie d <generator> NAME                          reverses any of the above, including
                                                      `d policy` (a policied scaffold's policy
                                                      goes with `d scaffold`)
    bogie doctor [-h]                                 markers once each, tools pinned, layout
                                                      files, every controller and namespace
                                                      constructed and mounted
    bogie app:update [--pretend]                      three-way merge to this Bogie's layout,
                                                      base rendered by the recorded version

Commands that name a task use a colon (`db:migrate`); the app's own binary uses spaces
(`blog db prepare`) and the tool accepts that too. `bogie help` is the
authoritative list.

Each generated app ships: the six rules in `AGENTS.md` with a recipe per
generator, `bin/ci` (drop and rebuild the test database, migrate down to zero
and back, sqlc diff, gofmt, vet, golangci-lint, build, tests, worker boot with
`--jobs`, then `gh signoff`), a development welcome page at `/`, a
go:embedded `public/404.html`/`500.html` for every other no-route request
and for a panic (added 2026-10-17, DESIGN.md §5), encrypted credentials with
env-only fallback, a Dockerfile and Kamal 2 config (staging plus a
production overlay, `.kamal/secrets` from the credentials), and no example
resource (removed 2026-10-03; the generators are the shape to copy).

## v1.0.0

Tagged 2026-11-14, the first stable release, with a GitHub release whose
body is `docs/release-notes/v1.0.0.md`. What it adds since v0.7.0, all
merged on 2026-11-13:

- #41: `db:status -h` / `--help` / `help` print usage through `WantsHelp`,
  the same way `doctor` does.
- #42: the generated `AGENTS.md` says `model:sync [TABLE]`, not `<model>`.
- #43: this section and `docs/release-notes/v1.0.0.md`.

The release notes hold the 1.x compatibility promise (`MintFor`,
`middlewares.Role`, the three-value `jobs.Workers`, `policies.Actor`,
`policies.ErrDenied`, `g job --every` and its restart-skip behaviour). They
also have the manual upgrade for an app whose token authentication predates
v0.7.0, which `app:update` does not move onto `MintFor`, `Claims.Role` or
`middlewares.Role`. Every 1.x release keeps that promise; a change that
breaks it waits for 2.0. The bogie-go.com version-bump PR merges after the
tag exists.

## v1.2.3

Tagged 2026-12-24; the notes are `docs/release-notes/v1.2.3.md`. `bogie new`
seeds a fresh 32-byte `crypto/rand` hex `secret_key_base` in development
credentials (#78), `bogie-go/credentials` is bumped to `v1.6.1`
(credentials#1) so new environment files created via `make credentials ENV=...`
do the same instead of writing `"initial: data"`, and `config.Config` adds an
optional `SecretKeyBase` (`SECRET_KEY_BASE` overrides it; `validate()` stays
non-blocking). `secret_key_base` is reserved in `bogie g config`. The 1.x
compatibility promise holds.

## v1.2.2

Tagged 2026-12-23; the notes are `docs/release-notes/v1.2.2.md`. The root
`Server` moves from `app/controllers/application.go` to
`app/controllers/server.go` (#76): `bogie new` writes the new name, and
generators, `destroy` and `doctor` use `server.go` only. An older app runs
`bogie app:update`, which three-way merges `application.go` into `server.go`
and removes the old file; until then, `g`, `d` and `doctor` stop on the
missing `server.go`, while the app itself keeps building and running.
The generated Kamal `.kamal/secrets` files warn against plaintext secrets
(#69, issue #68). The 1.x compatibility promise's listed APIs hold. The book
installs `@v1.0.0`; a reader on v1.2.2 sees `server.go` on the `insert` lines
the book prints as `application.go`.

## v1.2.1

Tagged 2026-12-13; the notes are `docs/release-notes/v1.2.1.md`. One change
since v1.2.0, for apps with jobs (#66, issue #65): recurring job schedules
move out of Go and into `config/recurring.yml`, keyed by `development`,
`test` and `production` as Rails 8's Solid Queue file is, so a `production:`
job never fires in development. `jobs.LoadRecurring` checks every section at
boot and refuses to start on a bad entry, and `app/jobs/jobs_test.go` checks
the app's own file in all three environments. `bogie g job NAME --every "..."`
and the new `--interval 15m` write a plain job plus an entry under
`production:`; `bogie d job` removes the entries. A schedule an older Bogie
wrote in Go keeps working, and `jobs.Workers` keeps its three return values.
`app:update` brings the file and its loader into older apps with jobs. The
Bogie Book still works as written; `book.html` stays `v1.2.x`. The 1.x
compatibility promise holds.

## v1.2.0

Tagged 2026-12-12; the notes are `docs/release-notes/v1.2.0.md`. Two changes
since v1.1.2, both opt-in or development-only. WebSocket channels (#62, issue
#58 Stage 1): `bogie g channel NAME` / `d channel NAME`, coder/websocket at
`/ws/<name>?room=...`, and `app/channels` with a Hub and a Postgres
LISTEN/NOTIFY `Broadcaster` (an in-memory one for tests); `bogie new` is
unchanged. And `bin/dev` (#64, issue #63): a `Procfile.dev` and an executable
`bin/dev` in every new app, `bogie dev` as the proxy, running `go tool goreman`
v0.3.19 with `-rpc-server=false`; `app:update` brings both files and the tool
into older apps. The Bogie Book still works as written; `book.html`'s note
moves to `v1.2.x`. The 1.x compatibility promise holds.

## v1.1.2

Tagged 2026-12-12; the notes are `docs/release-notes/v1.1.2.md`. One change
since v1.1.1: `bogie new` accepts hyphens in an app's name (`bogie new
my-app`, as `rails new my-app` does). The name stays as typed for the
directory, module, binary, image and service; the environment variable prefix
(`MY_APP_ENV`) and the Postgres database names (`my_app_development`) take it
with underscores (`scaffold.EnvPrefix`, `scaffold.DBName`, `Vars.DBName`). A
name without a hyphen generates byte for byte what v1.1.1 did, so no existing
app and nothing in the Bogie Book changes. `bin/ci` gains a hyphenated-app
step. The 1.x compatibility promise holds.

## v1.1.1

Tagged 2026-12-11; the notes are `docs/release-notes/v1.1.1.md`. One change
since v1.1.0: `bogie console` prints the SQL each query runs (#55), like a
Rails console. It is on at a terminal and off when piped (`--sql`, `--no-sql`,
`sql on|off` at the prompt), and arguments are redacted in production. An app
from v1.1.0 runs `bogie app:update` to have the store (`s`) logged too; `q`
and `db` are logged regardless. The 1.x compatibility promise holds.

## v1.1.0

Tagged 2026-12-11; the notes are `docs/release-notes/v1.1.0.md`. What
it adds since v1.0.1: `bogie console` (`bogie c`), `bogie runner`, `bogie g
script` and `d script`, and `app/boot.go`, the start-up the server, the runner
and the console share (#49, issue #48); #50 only fixes the repository's own
`bin/ci`. Everything is an optional command or file, so the 1.x compatibility
promise holds. `bogie app:update` brings an older app up to date (DESIGN §5a).

## Setting up a new machine

1. Go 1.26 or newer (`mise use go@latest` or the installer). The tool itself
   builds with 1.25, but a generated app needs 1.26: sqlc v1.31 requires it,
   and with an older Go on PATH `go test -cover` (so `bogie test` and
   `bin/ci`) fails under the auto-downloaded toolchain.
2. Docker with Compose v2; the generated apps' Postgres runs there on port 5440.
3. golangci-lint v2: `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest`.
   `bin/ci` looks on PATH, then in `$(go env GOPATH)/bin`, and fails loudly if
   it is missing. With mise, `go install` lands in the active Go's bin, which
   is on PATH.
4. `gh` logged in, plus `gh extension install basecamp/gh-signoff`. Without
   it `bin/ci` still runs green and says the run was not recorded.
5. `git clone git@github.com:bogie-go/bogie.git && cd bogie && go install . && bin/ci`.
   Green in a few minutes: it scaffolds two apps, one with `--jobs`, runs
   every generator and destroy into them, and runs their pipelines.

There is no hosted CI, by design. Run `bin/ci` before
pushing; on a clean tree a green run signs off the commit.

## How to work on it

- Templates are `templates/app/**`. `.tmpl` means text/template over
  `scaffold.Vars` (Name, Module, EnvPrefix, LayoutVersion, Jobs); a `dot_`
  path segment becomes a dotfile; `bin/` files are written executable; a
  template that renders to only whitespace produces no file (that is how
  `{{if .Jobs}}` leaves `app/jobs` out). Never leave a bare `.go` file under
  `templates/`: the tool's own build would compile it.
- Every rendered Go file must be gofmt-clean and pass the generated app's
  `.golangci.yml`, in both the plain and the `--jobs` shape. Mind newlines
  around `{{end}}`. Composite literals like `[]T{{...}}` are template actions;
  write them on separate lines.
- Generators are pure in `internal/generate` (clock passed in) and pinned by
  golden files: `go test ./internal/generate -update` rewrites them after an
  intended change; review the diff.
- Markers (`// bogie:controllers`, `bogie:wire`, `bogie:routes`, `bogie:jobs`,
  `bogie:config`, `bogie:env`, `bogie:validate`, `bogie:commands`)
  are edited by `internal/markers`: insert above, idempotent, import added,
  file formatted with `go/format`; every marker checked before any file is
  written. A namespace package carries its own `controllers` and `routes`
  markers, nested one level under the root's.
- A controller is a Go type in one file; a namespace is a Go
  package (`admin_controllers/`). Decided 2026-10-03, DESIGN.md §5; the first
  cut had a package per controller, which is not what kchat has.
- `bin/ci` here is the test of record for templates. A failed run leaves the
  scaffolded app under `/tmp/tmp.*` for a look; a green run removes it.
- The commit messages carry the reasoning; `git log` is worth reading.

## Decisions that are easy to undo by accident

- The layout by role and underscored package names on purpose; ST1003 is off and
  nothing else is.
- Test never reads a credentials file. Development reads the shared file,
  staging and production their own.
- Every generated column is NOT NULL with a default, so sqlc emits no pointers.
- A generator runs sqlc at once; the migrations are the schema sqlc compiles
  against.
- Migrate at boot is on by default; `<NAME>_MIGRATE_AT_BOOT=false` turns it off.
- River's schema comes from `rivermigrate` at `migrate`, not from `db/migrate`.
- Postgres is the only database, and SQLite was declined on 2026-10-03 for
  as long as River's SQLite driver is a preview (DESIGN.md §12.4).
- Tasks that destroy pass `--yes` through the tool; the binary in a container
  keeps asking.
- `models.ErrNotFound` and `ErrInvalid` live in `models.go`, not with a model.
- `g model` writes a spec for the model too (`app/models/<name>_test.go`): a plain call to `Validate` on the factory's defaults, plus where the next rule's Context goes. The app ships `app/models/models_suite_test.go` so it runs. `destroy` removes it with the model.
- **Layout, v0.5.0 (2026-10-27).** The types and their `Validate` are
  `app/models` (they were `app/domain`). sqlc writes only `db/sqlc`
  (`package sqlc`). The Store, `withTx` and the row <-> models conversion are
  `db/adapter` (`package adapter`; they were `app/models`). `withTx` hands its
  closure the `pgx.Tx` as well as the bound `*sqlc.Queries`. `bogie app:update`
  cannot make this move for an existing app, because it renames two packages:
  do it by hand (point `db/sqlc.yaml` at `package: "sqlc"`, `out: "sqlc"`,
  regenerate, move the hand-written files to `db/adapter`, then rename the
  imports) or keep the old layout.
- A hand-written store method goes in a sibling file (`db/adapter/<table>_extra.go`),
  not inside the generated `<table>.go`: that file is regenerated whole on
  the next `g model`, and a hand-written addition inside it is reported
  `conflict` instead of kept.
- The `NoRoute` chain (`staticFile`, `welcome`, `notFound` in
  `app/controllers`) relies on `c.Abort()`, not a plain `return`, to stop at
  the handler that answered: Gin's own driving loop calls the next handler
  regardless unless a prior one aborts. Dropping an `Abort()` call while
  "simplifying" one of these three reopens the bug DESIGN.md §5 describes —
  a later handler's content silently appended underneath an earlier one's.

## Loose ends

- **Launch essay**, drafted, needs the author's edits on four facts (city, the
  company link, "in production", file counts):
  https://claude.ai/code/artifact/7be1e8e6-8b29-4822-9627-134dc1bac8b8
- **Site**: https://bogie-go.com is live (2026-10-03): GitHub Pages from the
  `bogie-go/bogie-go.com` repo, `main` at the root, plain HTML, DNS at
  GoDaddy. Edit `index.html` there and push. In M5 it gets a `go-import`
  meta tag so `bogie-go.com/bogie` can be the vanity import path.
- **Console and runner (#48), built 2026-12-10; v1.1.0 tagged 2026-12-11 (notes in
  `docs/release-notes/v1.1.0.md`), v1.1.1 adds SQL logging.** What to
  watch: yaegi v0.16.3 is a Go 1.21-era interpreter and the gap widens with
  each Go release (`help` and the error hints send people to `bogie
  runner`); swap it behind `Evaluator` when yaegi v2 or ixgo can import the
  app's packages (v2.0.1 cannot yet). The first `bogie console` in an app takes
  about 6 s (symbols for five packages, then the host build), and rebuilds the
  symbols whenever `g model` or `go.mod` change. The first run also fetches
  yaegi and reeflective/readline into the host module (`.bogie/console/go.mod`,
  pins in `internal/commands/console.go`); the app's own `go.mod` has neither.
  reeflective asks the terminal for the cursor position as it draws, so a
  terminal that does not answer it would hang the prompt; piped, `TERM=dumb`
  and non-TTY runs never use it. **SQL logging (2026-12-11, #55, v1.1.1, DESIGN
  §12.14):** `adapter.WithQueryLog` and
  `app.WithQueryLog` in the app, `templates/console/sqllog.go` in the host;
  needs `bogie app:update` in a v1.1.0 app for `s` to be logged (q and db
  are logged regardless, and the console says so once). Checked against a
  real Postgres, piped and in a pty with TERM=dumb; the colored line editor
  was not driven from a pty (reeflective waits for a cursor-position reply),
  so the dimmed output is covered by unit tests only. `bin/ci` has a "console, runner" step
  (including a pseudo-terminal session when python3 exists); like the
  live-reload step it needs the app's Postgres. An "Old apps" step makes a
  v1.0.0 app and an a160fb9 app with `go run bogie@VERSION new` (module proxy,
  as `app:update` itself needs), runs `app:update` (and `--pretend`, and a
  second run), then a create/get/list console session and a runner script in
  `script/`. `app:update` also adds a `.bogie/` ignore line where the merge left
  none and removes yaegi from `go.mod` (DESIGN §5a). That step generates its model
  first and then drops and re-prepares the development database: the
  generators step leaves a migration stamped 2099 behind, and a model generated
  after it would otherwise be "out of order" and boot would refuse it.
- **Issue #11**, the rest of it: `bin/setup`, and a documented
  native-Postgres path next to the Compose one in both READMEs. Live reload
  landed 2026-10-06 (DESIGN.md §12.12), and so did the actionable hint: a
  failure to reach Postgres now says which of the three things went wrong
  (nothing listening, credentials refused, database not created) and what to
  run, keeping the original error. `app/services/database.Hint`, applied in
  `NewApplication` and in the `db`/`migrate` subcommands.
- **`bin/dev`**: built with hivemind on a `Procfile.dev` and withdrawn
  (2026-10-06) because Ctrl-C orphaned a process about one time in eight; built
  again 2026-12-12 (issue #63) on goreman, a `go tool` like Air, with `bogie dev`
  as its proxy. DESIGN.md §12.13 has both, and what `bin/ci` now checks: it stops
  `bin/dev` five times and `bogie dev` once and looks for anything left. If
  that step ever fails once in a while, it is the old problem back.
- `bin/ci` on macOS: the live-reload step uses GNU `sed -i` and `setsid`.
  BSD sed and a missing `setsid` fail that step, so put GNU sed and a
  `setsid` on PATH before running it on a Mac.
- `bogie-go/credentials` changelog has no 1.4.0 entry; 1.5.0 is the path move.
- Releases are cut by hand from a clean, pushed `main` with a green,
  signed-off `bin/ci`: an annotated tag, pushed, then `gh release create`.
  The `bin/release` script that earlier notes here describe is not in the
  repository. The install is `go install github.com/bogie-go/bogie@vX.Y.Z`,
  and only that: a tool for people about to write Go can ask for Go, so there is
  no Homebrew tap and nothing prebuilt (decided 2026-10-03). Until the tag,
  `@latest` installs the newest commit and reports it.
- `bogie version` reads the build: the release flag, or the module version
  Go stamped, which is the tag for `go install @vX.Y.Z` and
  `v0.0.0-<date>-<commit>` (`+dirty` if uncommitted) for a build from a
  clone; the same string goes into every generated `bogie.toml` (done
  2026-10-03). The launch essay remains for M5.
- kchat still imports `roonglit/credentials`; it can move whenever convenient.
- `g controller` actions are 501 stubs with no dependencies; wiring a
  dependency into one is by hand (the comments above the `bogie:wire` marker
  show the line, and a scaffolded controller shows the shape).
- Nested namespaces (`api/v1/posts`) are refused; v1 supports one level, and a
  version is a route group inside the namespace's `routes.go`.
