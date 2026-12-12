# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

Bogie is a Go API service generator: a CLI (`bogie`) that scaffolds an
API-only, Postgres-only Go service out of existing ecosystem tools (Gin,
sqlc + pgx/v5, goose, River, Kamal 2) and builds only what has no Go
equivalent: a project generator and generators that also *wire* new code in.
The generated app never depends on bogie itself (third-party libraries are fine,
yaegi among them as a dev-only tool, DESIGN.md §12.14). It is deliberately NOT a full-stack Go
framework; Andurel holds that slot.

`docs/DESIGN.md` is the source of truth; read it before changing the
architecture. `docs/STATUS.md` is where things stand, how to set up a machine,
and what is next; read it first in a new session. The README summarises both.

## Commands

    bin/ci              every check, locally: gofmt, vet, golangci-lint, the
                        tool's tests, then `bogie new` into a temp dir, the
                        generated app's own bin/ci, and a /healthz check.
                        Green on a clean tree ends with `gh signoff`. There
                        is no hosted CI; run this before pushing.
    make test           go test -race -cover ./...   (the tool only)
    make scaffold       generate an app in a temp dir and build/vet/test it
    go run . new NAME   try the generator; add --pretend to see the plan
    bin/ci              also generates a model, migration, controller and
                        service into the fresh app, runs its pipeline,
                        destroys them, and runs it again
    go test ./internal/generate -update   rewrite the generators' golden files
                        after an intended output change; review the diff

Templates live in `templates/app`. A `.tmpl` suffix means text/template with
`scaffold.Vars`; a `dot_` path segment becomes a dotfile; files under `bin/`
are written executable. The rendered Go must be gofmt-clean and pass the
generated app's `.golangci.yml`, which bin/ci enforces.

## Decisions already made (do not re-litigate; change `docs/DESIGN.md` first if they must change)

- **Familiar command spelling.** A command that names a task uses a colon:
  `db:migrate`, `db:rollback`, `credentials:edit`, `app:update`, `model:sync`; `server`,
  `generate`, `new` are plain words. Vocabulary, layout and file names stay
  conventional wherever the thing has a common word: model, controller,
  migration, seed.
- **Glue, then gaps.** For every concern, use the ecosystem tool listed in
  DESIGN.md §2 and wire it once. Only build what is missing. New features must
  pass: is there an ecosystem tool? If yes, wire it; if no, is the gap big enough
  to own?
- **Not a runtime framework.** No `bogie.Application`, no base classes, no DSL.
  Bogie renders `go:embed`ded `text/template` templates and shells out.
- **A layout by role, on purpose.** Generated apps use `app/controllers`,
  `app/services`, `app/models`, `db/migrate` etc. Do not "fix" this into
  idiomatic Go layout. No `spec/` directory; shared test helpers live in `test/` (DESIGN.md §3). The
  reference implementation is kchat at `/home/mac/developments/klangtech/kchat`,
  pinned to commit 485b80f; extraction order and the findings it fixes are in
  DESIGN.md §9. kchat is reference code, never edited from this repo.
- **Two CLIs.** The installed `bogie` tool knows templates and layout (`new`,
  `g`, `d`, `doctor`, `app:update`). The generated app's own binary knows config
  and the database (`serve`, `worker`, `db …`, `migrate …`) because it must also
  run inside the deployed container. `bogie db migrate` is a thin proxy for
  `go run . db migrate`; development runs the code production runs.
- **Wiring via marker comments (v1).** Generators insert lines above
  `// bogie:controllers` and `// bogie:routes` markers, idempotently. The root
  `Server` uses named fields, never positional constructor args. A missing marker
  is a named error with no partial write. `bogie doctor` checks every marker
  exists exactly once. AST editing and a generated registry file were considered
  and rejected for v1 (§5).
- **Generator output is one line per file:** `create` / `insert` / `skip` / `conflict`
  per file, `--pretend` for dry runs, never overwrite without `--force`.
- **Postgres only** in v1. SQLite was considered and declined on 2026-10-03
  (§12.4): River's SQLite driver is a preview, so `--jobs` would break, and
  the database is wired in nine places. Attribute type mapping (`string`→`varchar`,
  `text`→`text`, `datetime`→`timestamptz`, `references`→`uuid` + FK, etc.) is
  in §5. A bare field with no `:type` defaults to `string`.
- **API-only, no views.** Decided 2026-09-30.
- **`public/` and a three-handler `NoRoute` chain, not views.** Decided
  2026-10-17 (DESIGN.md §5): `staticFile` → `welcome` (development only) →
  `notFound`, serving `public/404.html`/`500.html` go:embedded, the way a
  web server serves a `public/` folder ahead of the app — no template engine,
  nothing above the router. In Gin, a handler that does not call `c.Abort()`
  does not stop the chain by itself; `staticFile` and `welcome` both do,
  once they have actually written a response.
- **Jobs are River, opt-in via `--jobs`.** Not asynq: no Redis, transactional
  enqueue, typed args. Reasoning in §12.2. River's schema is applied by the
  app's `migrate` through rivermigrate, not copied into db/migrate. Seeds and
  migrations both go through the app binary (`db seed`, `db migrate`), never
  the goose CLI directly.
- **Seeds are plain Go, not goose.** Decided 2026-10-16, superseding versioned
  goose SQL (§4.1): `db/seeds/*.go`, one function per file, `bogie g seed NAME`,
  registered above `// bogie:seeds` in `db/seeds/seeds.go` the same way a
  controller or job registers itself. `db seed` runs every seed every time —
  there is no version table — so each one is written to be idempotent. No mature Go seeding tool exists to
  glue in instead; reusing goose specifically for seeds cost a second
  provider, a second table, and no path to a seed that calls real application
  code without inventing another wiring marker.
- **Templates are conditional with `{{if .Jobs}}`.** A template that renders
  to only whitespace produces no file. Mind the newlines around `{{end}}`:
  the rendered Go must stay gofmt-clean, and bin/ci checks both the plain and
  the --jobs app.
- **Agent-first.** Generated apps ship an `AGENTS.md` (with `CLAUDE.md` as
  symlink/include) containing the six layout rules, commands, and per-task
  recipes that each start with `bogie g …`. Template comments should say what a
  line is *for*.
- **Live reload is Air, development only.** `bogie server` and `bogie worker`
  run the app under Air (pinned as a `tool` dep, settings in the app's
  `.air.toml`); `make server` and `make worker` never reload, and nothing
  reloads outside development. Deleting `.air.toml` turns it off — §12.12.
- **`bin/dev` is goreman on a `Procfile.dev`.** `bogie dev` and `bin/dev` run
  `go tool goreman` (pinned as a `tool` dep like Air, never imported) over the
  app's `Procfile.dev`: `web: bogie server`, and `worker: bogie worker` with
  `--jobs`. hivemind was tried first and withdrawn because Ctrl-C orphaned a
  process; §12.13 has those measurements and why goreman is different. `bin/ci`
  stops `bin/dev` five times and `bogie dev` once and fails if any Air, binary
  or port survives, so keep that step when touching `runStoppable`, `.air.toml`
  or the Procfile. `-rpc-server=false` stays: goreman's control port listens on
  every interface.
- **A console on yaegi, a runner on `go run`.** Decided 2026-12-10 (DESIGN.md
  §12.14, issue #48): `bogie console`/`c` interprets with yaegi v0.16.3 behind
  an `Evaluator` interface; `bogie runner FILE` compiles the same names as real
  Go. Both generate a dev-only host under the app's gitignored `.bogie/` and
  boot through `app.Boot` (`app/boot.go`), which the server uses too. The host
  is a nested module (`.bogie/console/go.mod`, replacing the app with `../..`)
  that pins yaegi and the line editor reeflective/readline (history in
  `.bogie/console_history`, colors from a small `go/scanner` highlighter, both
  off unless stdin and stdout are terminals and `NO_COLOR` is empty), so the
  app's `go.mod` never mentions either and they are never linked into a
  deployed binary. Scripts for the runner live in `script/` (`//go:build
  ignore` + `package main`; `bogie g script NAME`), never the app root.
  `bogie app:update` brings an older app up to date for both (boot.go, script/,
  the `.bogie/` ignore lines, yaegi out of go.mod; DESIGN §5a). The store API is
  untouched.
- **WebSocket channels are opt-in, on coder/websocket and Postgres
  LISTEN/NOTIFY.** Decided 2026-12-12 (DESIGN.md §12.15, issue #58 Stage 1):
  `bogie new` writes nothing for them; the first `bogie g channel NAME` adds
  `app/channels` (a Hub, a `Broadcaster` interface, `PostgresBroadcaster` on a
  dedicated LISTEN connection, `MemoryBroadcaster` for tests), pins
  coder/websocket v1.8.16, starts the hub above `// bogie:wire` and closes it
  first in `Application.Close`. A channel is an `http.Handler` mounted with
  `gin.WrapH` at `/ws/<name>`; `d channel` keeps `app/channels`. No Redis.
- **No telemetry.** MIT, single maintainer.

## The six rules the generated app enforces

These come from DESIGN.md §3 and are baked into templates and `.golangci.yml`:

1. `ctx context.Context` first for anything doing I/O.
2. Interfaces are declared by the consumer.
3. `app/models` imports nothing third-party.
4. Constructors return `(T, error)`; only `main` exits.
5. `*gin.Context` never travels below `app/controllers`.
6. No `util/`, `helpers/`, `common/`.

## Testing strategy for the tool (DESIGN.md §8)

When implementation starts, tests are expected to take three forms:
golden-file tests per generator, a CI scaffold job that runs `bogie new` then
builds/vets/lints/tests the result against a real Postgres, and marker-removal
tests that assert a named error and no partial write.

## Open questions (DESIGN.md §12)

Whether migrate-at-boot stays the default (§12.11). Views, jobs, credentials,
live reload (§12.12) and the models package name (`app/models/`, fixed; it was `app/domain/` until 2026-10-27) are
decided, and so is `bin/dev` (§12.13, goreman). Still open: `bin/setup` and an
actionable hint when Postgres is unreachable, which are the rest of issue #11.

## Milestones

M0 decide → M1 `bogie new` producing an app that builds, migrates and serves →
M2 generators + markers + doctor + golden tests → M3 agent layer → M4 dogfood
against kchat → M5 publish → M6 `app:update`. All built; v0.1.0 tagged
2026-10-03, v1.0.0 the latest (2026-11-14). `docs/STATUS.md` has what is next.
