<p align="center"><img src="docs/bogie.png" width="260" alt="Bogie's mascot: a gopher and a red gem riding a mine cart along a track"></p>

<h1 align="center">Bogie</h1>

<p align="center"><strong>A Go API service, from zero to production.</strong><br>
A CLI that scaffolds an API-only, Postgres-only Go service
out of Gin, sqlc, goose, River and Kamal, with generators that also wire the code in.</p>

<p align="center">
  <a href="https://pkg.go.dev/github.com/bogie-go/bogie"><img src="https://pkg.go.dev/badge/github.com/bogie-go/bogie.svg" alt="Go Reference"></a>
  <a href="https://goreportcard.com/report/github.com/bogie-go/bogie"><img src="https://goreportcard.com/badge/github.com/bogie-go/bogie" alt="Go Report Card"></a>
  <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/bogie-go/bogie" alt="Go version"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/bogie-go/bogie" alt="MIT License"></a>
  <a href="https://github.com/bogie-go/bogie/releases/latest"><img src="https://img.shields.io/github/v/release/bogie-go/bogie?sort=semver" alt="Release"></a>
</p>

```sh
go install github.com/bogie-go/bogie@latest
bogie new blog && cd blog
make up && bogie db:prepare && bogie s   # Postgres via Compose, then serve on :8080
```

<p align="center"><img src="docs/assets/bogie-demo.gif" width="720" alt="Terminal demo, about 45 seconds, on v1.1.0: bogie new demoapp, make up to start Postgres, bogie g scaffold post printing its create and insert lines, bogie db:prepare, bogie s, then curl calls that create a post and list it back, bogie c running s.ListPosts(ctx, 20) and printing the post, and bogie runner script/titles.go printing its title"></p>

---

Go gives you freedom, and with it a long list of decisions before the first
endpoint works: which router, how to talk to the database, where migrations
live, how jobs run, how secrets are stored, how it ships. Getting those right
is the hard part of a Go service, and every team makes them again from
scratch.

**Why Bogie exists.** Bogie makes those decisions once, out of tools the Go
ecosystem already ships, so a service starts from a layout and a pipeline that
already work. It builds only what has no equivalent: the generator that creates
a new service, and generators that also **register** what they write, because
Go has no autoload.

The generated app **never depends on Bogie itself**: no package of it imports
the tool, and nothing in it calls back. Delete the tool tomorrow and the app does
not notice. Third-party libraries are another matter: Gin, sqlc's pgx, River
and the rest are the point, and yaegi, the interpreter behind `bogie console`, is
one too, kept as a development tool the deployed binary never links.

<p align="center"><img src="docs/welcome.webp" width="640" alt="The welcome page a new app serves at / in development"></p>

## Install

```sh
go install github.com/bogie-go/bogie@latest
```

You need **Docker with Compose v2** (or your own Postgres, see
[below](#your-own-postgres-without-docker)) and **Go 1.26+**. The tool itself builds
with Go 1.25, but the app it generates needs 1.26, because the pinned sqlc
requires it. The generated app runs its Postgres in Compose on port 5440, so it
stays clear of a Postgres already running on 5432.
sqlc and goose are pinned in the generated app's `go.mod` under `tool`, so
there is nothing else to install globally.

Required for `bin/ci`: [golangci-lint v2](https://golangci-lint.run/)
(`go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest`).
Optional: `gh extension install basecamp/gh-signoff`, so a green run signs off
the commit.

`@latest` is the newest tagged release, and `bogie version` prints it. For
`main` as it stands, `go install github.com/bogie-go/bogie@main`; for a
clone, `go install .`.

## Quickstart

<p align="center"><img src="docs/assets/bogie-new-controller.gif" width="640" alt="Terminal demo, about 13 seconds, on v1.1.0: bogie new blog, then bogie g controller pages home about printing its create and insert lines, then go build succeeding"></p>

```sh
bogie new blog                                  # an empty API service
cd blog
make up                                         # Postgres on :5440 via docker compose
bogie g scaffold post title:string body:text    # migration, SQL, model, store, controller, wired
bogie db:prepare                                # create, migrate, seed
bogie s                                         # bogie server: serves on :8080; migrates at boot,
                                                #   rebuilds and restarts on save
```

With `--jobs`, `bin/dev` (or `bogie dev`) starts the server and the worker together, each reloading on save.

From another terminal:

```sh
curl localhost:8080/healthz
curl -X POST localhost:8080/posts -H 'content-type: application/json' \
     -d '{"title":"Hello","body":"from Go"}'
curl localhost:8080/posts
```

Tests use their own database, `blog_test`. Create it once before `bogie test`:

```sh
BLOG_ENV=test bogie db:prepare    # the prefix is the app name, upper-cased: bogie new shop → SHOP_ENV
bogie test
```

`bin/ci` rebuilds the test database itself. Postgres for every Bogie app listens
on :5440, so run `make down` in one app before `make up` in another.

### Your own Postgres, without Docker

Docker only runs the bundled Postgres; the app needs one it can reach. To use
one you already run, point the app at it (the role needs `CREATEDB`, or create
the databases first):

```sh
export DATABASE_URL='postgres://USER:PASSWORD@localhost:5432/blog_development?sslmode=disable'
bogie db:prepare
bogie s
```

To keep the URL out of your shell, set `database.url` with
`bogie credentials:edit` instead. Tests never read the credentials or
`DATABASE_URL`, so a run can never touch development data; they take
their own URL:

```sh
export BLOG_TEST_DATABASE_URL='postgres://USER:PASSWORD@localhost:5432/blog_test?sslmode=disable'
BLOG_ENV=test bogie db:prepare
bogie test
```

`make up`, `make down`, `make psql` and `bin/ci`'s database step
(`docker compose up`) still use Docker.

`bogie g scaffold` prints what it did:

```
      create  db/migrate/20261003054047_create_posts.sql
      create  db/queries/posts.sql
      create  app/models/post.go
      create  app/models/post_test.go
      create  db/adapter/posts.go
      create  db/adapter/posts_test.go
      create  test/factories/posts.go
      create  app/views/posts.go
      create  app/controllers/posts_controller.go
      create  app/controllers/posts_controller_test.go
      insert  app/controllers/server.go: Posts *PostsController
      insert  app/application.go: server.Posts = controllers.NewPostsController(store, log)
      insert  app/controllers/routes.go: s.Posts.SetupRoutes(&r.RouterGroup)
         run  sqlc generate
```

`bogie d scaffold post` takes all of it out again, including the three
registration lines. `bogie doctor` checks that every marker is intact and
every controller is constructed and mounted.

`bogie new` does not run `git init`. Once the app is in git, the commands that
rewrite several existing files at once (`bogie g job` in an app made without
`--jobs`, `bogie model:sync`, `bogie app:update`) refuse to run while the tree has
uncommitted changes, so the change is one diff you can review or undo. Commit
first:

```sh
git init && git add -A && git commit -m "bogie new blog"
```

## What you get

One command surface, spelled the same everywhere:

| Command | What it does |
| --- | --- |
| `bogie new blog` | an empty API service (`--jobs` adds River, `--id=uuid` swaps the default bigint id scheme for uuid) |
| `bogie g model post title:string` | migration, queries, model type, store, then sqlc |
| `bogie g scaffold post …` | the model, JSON views and a wired controller; `--only index,show` writes just those actions; `admin/pages` is a model of its own (`admin_page`, table `admin_pages`) with its controller in the admin namespace |
| `bogie g scaffold_controller admin/categories` | the HTTP half over a model that already exists, mounted under a namespace; the attributes are read from the model |
| `bogie g controller posts index show` | a controller, registered as it is written |
| `bogie g controller admin/reports` | a namespace is a package |
| `bogie g job send_welcome` | a River worker on the same Postgres. `--every "0 9 * * *"` or `--interval 15m` also schedules it under `production:` in `config/recurring.yml`, Rails 8-style (RunOnStart off) |
| `bogie g config smtp address:req port:int=1025 password:secret` | a typed group of the credentials file, registered, with development values; `smtp.address` is `SMTP_ADDRESS` |
| `bogie g policy post` | `app/policies/post_policy.go`: one function per action over an actor and the model, a table spec, and a service that checks it. Allows only what the actor owns |
| `bogie g scaffold post … --policy` | the same, wired through the controller, which answers 403 on a denial. Needs `bogie g authentication token` first |
| `bogie g authentication secret\|token\|api_key` | a middleware for a route group (shared secret, JWT bearer token, or hashed API key), its config and credentials entry, and a `WithSecret` / `WithUser` / `WithAPIKey` helper; you mount the routes it guards |
| `bogie db:migrate`, `db:rollback`, `db:seed` | run by the app's own binary |
| `bogie db:status` | host, port, database, Postgres version, latest goose migration and how many are pending, and how many tables; read-only, same settings as `bogie server` |
| `bogie credentials:edit` | an encrypted file, key never committed |
| `bogie console` (`bogie c`) | a Go prompt (yaegi) with `ctx`, `s` (the store), `models`, and raw `q` / `db` loaded; state carries across lines, and piped lines run as a script. At a terminal it prints the SQL each query runs, like the Rails console (`--no-sql` or `sql off` stops it, `--sql` turns it on when piped, arguments are redacted in production). Quiet start (`Loading development environment …`), a `blog(dev):001>` prompt, `help`, `exit`. At a terminal: Up/Down history kept in `.bogie/console_history`, Left/Right, Ctrl-A/Ctrl-E, and Go colored as you type (`NO_COLOR` turns the colors off; piped output is always plain) |
| `bogie g channel chat` | a WebSocket endpoint at `/ws/chat?room=...` (coder/websocket), registered. The first channel adds `app/channels`: a Hub, and a Broadcaster over Postgres LISTEN/NOTIFY, so a client on any server gets every message without Redis. Opt-in: `bogie new` has none of it |
| `bogie g script NAME`, `bogie runner script/NAME.go` | a Go file in `script/` (`//go:build ignore`, so `go build ./...`, `go vet` and the linters skip it) run against the same boot and names, compiled with `go run`: real Go, generics included. Any file runs, anywhere: statements, or a `func run() error` |
| `bogie s`, `bogie t`, `bin/ci` | serve with live reload, test, and the whole pipeline |
| `bogie dev` (`bin/dev`) | everything in the app's `Procfile.dev` at once, as Rails' `bin/dev` does: the server, and the worker in a `--jobs` app, each reloading on save, their output prefixed by name. Ctrl-C stops them all. Runs `go tool goreman`, pinned in the app's `go.mod` beside Air (development only: not imported, not in the image). `bogie dev web` starts just that one; add your own lines (a CSS watcher, a tunnel) to `Procfile.dev` |

Every new app also ships:

- **`AGENTS.md`** (and `CLAUDE.md`): the layout rules, the commands, and a
  recipe per task, each starting with `bogie g …`. An agent that runs the
  generator gets the registration right. One that writes it by hand has to
  work it out again.
- **`bin/ci`**: the whole pipeline, run locally. It rebuilds the
  test database, migrates down to zero and back up, runs `sqlc diff`, gofmt, vet,
  golangci-lint, the build and the tests. A green run ends with `gh signoff`.
  There is no hosted runner.
- **Deploy**: a Dockerfile and Kamal 2 config (`config/deploy.yml` for staging,
  plus a production overlay). The image carries the encrypted credentials and
  never the key.
- **Two binaries' worth of commands in one**: `bogie` knows templates and
  layout. The app's own binary (`blog serve | worker | db … | migrate …`)
  knows config and the database, so the commands you run in development are
  the ones the deployed container runs.

## Why Bogie

**Glue, then gaps.** For each concern, Bogie picks one ecosystem tool and
wires it once:

| Concern | Choice |
| --- | --- |
| HTTP | Gin |
| Queries | sqlc + pgx/v5. SQL in `.sql` files, checked against the migrations at generate time |
| Migrations | goose, SQL files embedded in the binary |
| Seeds | plain Go in `db/seeds`, one function per file; `db seed` re-runs every one, so each is written to be safe to run twice |
| Background jobs | River, opt-in with `--jobs`: Postgres-backed, no Redis, enqueue in the same transaction |
| Credentials | [`bogie-go/credentials`](https://github.com/bogie-go/credentials), an encrypted file committed as ciphertext, with a key that is never committed |
| Deploy | Kamal 2 |
| Logging | `log/slog` |

Bogie only builds what has no Go equivalent: `new`, generators that wire,
`destroy`, `doctor`, and the command surface.

### Compared with

| | Bogie | [Andurel](https://github.com/mbvlabs/andurel) | [go-blueprint](https://github.com/Melkeydev/go-blueprint) | [Buffalo](https://github.com/gobuffalo/buffalo) | Hand-rolled |
| --- | --- | --- | --- | --- | --- |
| Shape | scaffolder, then gone | scaffolder | project starter | framework with its own runtime | — |
| Scope | API-only, Postgres-only | full-stack: views, frontend, DI | choose-your-stack starter | full-stack | anything |
| Generators after `new` | yes, and they wire (`g`, `d`, `doctor`) | yes | no, `create` only | yes | — |
| Audience | a team that wants a Go API service with the decisions made | a full-stack Go app | anyone starting a Go project | Go web apps | — |

The short version: **if you want a full-stack framework in Go, with views,
use Andurel**, which does that well. If you want a blank Go project with your
pick of router and database, go-blueprint is quicker. Bogie is for the
narrower case: an API-only service on Postgres, where you would rather start
from decisions already made than make them again.

### What it is not

- **Not a framework.** No `bogie.Application`, no base classes, no DSL.
  Bogie renders `go:embed`ded templates and shells out.
- **Not full-stack.** API-only, no views. Whatever renders (a web app, a mobile app) calls it.
- **Not configurable (yet).** Postgres only, Gin only, one choice per concern.
  SQLite is deliberately out until River's SQLite driver is stable
  ([DESIGN.md §12.4](docs/DESIGN.md)).
- **Not the usual Go layout, on purpose.** Files live by role:
  `app/controllers`, `db/migrate`, underscored package names for namespaces.
  Every file has one obvious home. If that layout bothers you, this tool will
  too.

## Status

**v1.2.3, single maintainer, MIT.** Working today: `bogie new` (with or
without `--jobs`); `g`/`d` for `scaffold`, `model`, `migration`, `controller`,
`service`, `seed`, `job`, `channel`, `authentication`, `policy` and `config`; `doctor`; the `db:*` and `credentials:*` tasks; `server` and
`worker` (both live-reload under Air in development), `dev` (both together, from a `Procfile.dev`), `console` and `runner`, `test`, `lint`, `ci`; `model:sync`; and `app:update`.
Generated apps test with Ginkgo v2 and Gomega: a `test/` tree (`testdb`,
`testapp`, `factories`, `requests`) for what tests share, a suite file per
package, and specs from every generator (v0.4.0 and v0.4.1). v0.4.2 words the generated model specs as one Describe per store method; v0.5.0 moves the layers: `app/models` (types), `db/sqlc` (generated), `db/adapter` (the Store). v0.5.1 drops the Rails wording, has `g model` write the model's own spec, and words the generated not-found tables as sentences. v0.5.2 declares the model spec's variable and BeforeEach at the Describe, so its example Context compiles where it sits. v0.5.3 adds `--only ACTIONS` to `g scaffold` and `g scaffold_controller [NS/]RESOURCE`, the HTTP half of a scaffold for an existing model. v0.5.4 names a namespace package `admin_controllers` (plural, like every other directory) and lets `g scaffold admin/pages` make the model `admin_page`, as Rails does. v0.5.5 makes the generated "is mounted" spec look the route up instead of expecting a non-404, and keeps snake_case model names out of Go identifiers. v0.5.6 names the adapter suite "Adapter", says "model" where generated comments said "domain", camelCases route-group variables, and drops the `exit status 1` that `go run` adds after an app has already said what failed. v0.6.0 adds `bogie model:sync [TABLE]`, which follows a migration written by hand: it adds the field for each new column and removes the field for each dropped one, rewrites the queries, the store and the factory from the columns and merges them with your copy, and leaves Validate and everything else of yours alone; and the `:null` attribute modifier, for a column that may be NULL. v0.6.1 makes `model:sync` remove a field only when a migration dropped its column, so a field you added for a count or a joined name stays, and stops it running sqlc over files that have conflict markers. v0.6.2 gives a namespaced controller views of its own, flat and prefixed like a model (`app/views/admin_products.go`, `AdminProductResponse`), instead of sharing the public ones. v0.6.3 writes `db/adapter/uuid.go` when a `uuid` attribute lands in an app with bigint ids (the model did not compile), makes `model:sync` tell a uuid column from a string one, and makes `g job --pretend` write nothing, not even `app/jobs`. v0.6.4 makes a generated `Create` and `Update` answer a foreign key that names nothing (a `references` column) as `ErrInvalid` ("post_id does not exist"), so a controller says 422, not 500. v0.6.5 gives the generated `testapp` a `Put`, beside Get, Post, Patch and Delete. v0.6.6 fixes the deploy template's job role, `cmd: worker`, not `cmd: NAME worker`: the image's ENTRYPOINT is already the binary, so the old line started a second web server where the worker should have run. v0.6.7 makes the same fix in the production overlay (`deploy.production.yml`), which v0.6.6 missed, and has the `status` alias ask the web role only, since a job container serves no HTTP. v0.6.8 adds a hint to goose's out-of-order migration error (rename the new file with a later timestamp), and says in the generated factory's header that `model:sync` is the one thing that rewrites it after `g model` wrote it. v0.7.0 adds `g policy` and `g scaffold --policy`, the token `role` claim and `MintFor`, `db:status`, `g job --every`, `doctor -h`, and `make up` printing the published port. v1.0.0 is the first stable release: the APIs under the 1.0 compatibility promise stay as they are for every 1.x, and it fixes `db:status -h` plus the AGENTS.md `model:sync [TABLE]` wording. v1.0.1 fixes `bogie g job` leaving an app half-enabled (no `worker` command, no `app/jobs` import, `jobs = false`) when another file conflicted, and has `bogie doctor` and `g job` detect and repair that state. v1.1.0 adds `bogie console` (`bogie c`), a Go prompt on the booted app, and `bogie runner FILE.go`, which runs a script against it as compiled Go; `bogie g script` and `d script` with the `script/` folder; and `app/boot.go`, one start-up shared by the server, the console and the runner. v1.1.1 makes the console print the SQL each query runs, like a Rails console, at a terminal; `bogie app:update` adds the store logging to a v1.1.0 app. v1.1.2 lets `bogie new` take a hyphen in the app name, as `rails new my-app` does (`bogie new my-app` keeps `my-app` for the directory, module and binary, and uses `MY_APP_ENV` and `my_app_development` where a hyphen cannot go); a name without one generates exactly what it did. v1.2.0 adds `bogie g channel` and `d channel`, opt-in WebSockets at `/ws/<name>?room=...` on coder/websocket with a Hub and a Postgres LISTEN/NOTIFY broadcaster, so every server's clients get every message without Redis; and `bin/dev`, `Procfile.dev` and `bogie dev`, which run the server and the worker together with goreman (a pinned `go tool`), as Rails' `bin/dev` does. v1.2.1 moves recurring job schedules into `config/recurring.yml`, keyed by environment like Rails 8's Solid Queue file, so a `production:` job never fires in development; `bogie g job --every` and the new `--interval 15m` write an entry under `production:`, and a schedule an older Bogie wrote in Go keeps working. v1.2.2 moves the root `Server` from `app/controllers/application.go` to `app/controllers/server.go`, so a new app has one `application.go` and the root package matches a namespace's `server.go`; an older app runs `bogie app:update`, which merges the old file into `server.go` and removes it. The generated Kamal `.kamal/secrets` files warn against plaintext secrets. v1.2.3 seeds a random 32-byte hex `secret_key_base` on `bogie new` and on new credentials files (via `bogie-go/credentials` v1.6.1), adds an optional `Config.SecretKeyBase` (`SECRET_KEY_BASE` overrides it, boot stays non-blocking), and reserves `secret_key_base` in `bogie g config`. The APIs in the 1.0 compatibility promise do not change.

Known gaps:

- `bogie app:update` (a three-way merge that moves an app to the current
  templates, using the version recorded in `bogie.toml`) is new. It has been
  exercised across v0.1.0 to v0.2.x (apps generated by v0.1.0 updated to
  v0.2.1 and v0.2.2), but it has had little real-world use.
- `g controller` actions start as 501 stubs. Wiring a dependency into one is by
  hand (the comment above the `bogie:wire` marker shows the line).
- One level of namespace. `api/v1/posts` is refused; a version is a route
  group inside the namespace.

Exact state and machine setup: [`docs/STATUS.md`](docs/STATUS.md).
The design and the reasoning behind each choice: [`docs/DESIGN.md`](docs/DESIGN.md).

No telemetry, now or later.

## Contributing

Issues and design arguments are welcome, especially from people who
have shipped a Go service. Before a PR: `go install . && bin/ci` (about a
minute; it scaffolds two apps, runs every generator and `destroy` against them,
and runs their pipelines). There is no hosted CI, so `bin/ci` is the check of
record. The decisions in `docs/DESIGN.md` are deliberate. If one needs to
change, change the doc first.

## Links

- Website: <https://bogie-go.com>
- Design: [`docs/DESIGN.md`](docs/DESIGN.md) · Status: [`docs/STATUS.md`](docs/STATUS.md)
- Credentials library: [bogie-go/credentials](https://github.com/bogie-go/credentials)

A **bogie** (BOH-gee) is the wheeled frame under a rail car that carries it
along the track. The car body, your application code, is yours.

## License

MIT. See [`LICENSE`](LICENSE).

## Sponsor

Bogie is free and open source. If it saves you time, you can support its
development through [GitHub Sponsors](https://github.com/sponsors/bogie-go).
