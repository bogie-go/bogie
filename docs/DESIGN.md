# Bogie — design

Status: **draft for review**, revised 2026-09-30. Nothing here is built.

The tool is called **Bogie** (§11): the wheeled frame under a rail car that
carries it along the track. The command is `bogie`.

---

## 0. The one-line version

**A Go API service, from zero to production.** A CLI that scaffolds it out of tools
the Go ecosystem already ships, and builds only the parts that have no
equivalent. Not a framework, not full-stack: the network-facing service a team
eventually needs, with a conventional layout and generators that wire.

    go install github.com/<org>/bogie@latest
    bogie new blog
    cd blog && bogie server

The generated app **never depends on bogie itself**: nothing in it imports the
tool or calls back to it, so after `bogie new` the code is the user's. Ecosystem
libraries are fine, among them yaegi and a line editor as development-only dependencies of the console host (§12.14).

---

## 1. Goals and non-goals

Goals

1. A developer can read, run and extend a generated service on day one,
   because the layout, the commands and the vocabulary are conventional.
2. **Agents write most of the Go.** The scaffold is built so an agent extends it
   by running generators and following written conventions, not by inventing
   structure. Guardrails matter more than boilerplate savings.
3. Small to maintain: the tool renders templates and shells out. It does not
   contain a router, an ORM, a job queue or a template engine.
4. Extracted from working code — kchat — and kept honest by generating an app in
   CI and building it.

Non-goals

- A runtime framework. No `bogie.Application`, no base classes, no DSL.
- Swappable parts in v1. One choice per concern; flags come when someone needs one.
- Idiomatic-Go-layout purity. The layout is by role on purpose (kchat
  `CLAUDE.md`: "Do not 'fix' this into idiomatic Go layout").
- Replacing the main application. The target is a team that needs a Go service
  for something that touches a network.

---

## 2. Principle: glue, then gaps

Use whatever the Go ecosystem provides. Wire it once. Build only what is missing.

| Concern | Choice | Kind |
| --- | --- | --- |
| HTTP router | **Gin** | ecosystem |
| Query layer | **sqlc** + pgx/v5 | ecosystem |
| Migrations | **goose**, SQL files | ecosystem |
| Background jobs | **River** (Postgres, pgx/v5), opt-in via `--jobs` — decided §12.2 | ecosystem |
| WebSockets | **coder/websocket v1.8.16**, opt-in via `bogie g channel NAME`; a Hub and a `Broadcaster` over **Postgres LISTEN/NOTIFY** in `app/channels`, so every server's clients get every message without Redis — decided 2026-12-12, §12.15 | ecosystem (glue) + a small gap (the hub, the broadcaster) |
| Credentials | `bogie-go/credentials` | ecosystem (ours) |
| Deploy | **Kamal 2** | ecosystem |
| Lint / test | golangci-lint, `go test` | ecosystem |
| CI | **`bin/ci`**, run locally; `gh signoff` records the green run on the commit | **gap** (a port) |
| Task runner | `make` | ecosystem |
| Live reload | **Air**, pinned as a `tool` dep; `bogie server` and `bogie worker` run under it in development only — decided §12.12 | ecosystem |
| Dev processes (Foreman) | **goreman**, pinned as a `tool` dep, on a generated `Procfile.dev`; `bin/dev` and `bogie dev`. hivemind was tried first and withdrawn over Ctrl-C orphaning a process — §12.13 | ecosystem |
| Logging | `log/slog` | stdlib |
| Tool versions | Go 1.25+ for the tool (what gin v1.12 needs), Go 1.26+ for a generated app (what sqlc v1.31 needs); `tool` directive in `go.mod` | ecosystem |
| Project generator | **bogie new** | **gap** |
| Generators that also *wire* | **bogie g** | **gap** |
| One command surface (`db:*`, `s`) | app binary + `bogie` proxy | **gap** |
| Conventions and agent instructions | `AGENTS.md`, `docs/` | **gap** |
| Console | **yaegi v0.16.3** behind a small `Evaluator` interface and **reeflective/readline v1.3.0** for the prompt (history, emacs keys, live colors), in a per-app dev-only host module under `.bogie/console`; `bogie runner script/NAME.go` compiles the same code as real Go for what yaegi cannot do — decided 2026-12-10, §12.14 | ecosystem (glue) |

Why sqlc suits agent-written code: SQL lives in `.sql` files, the compiler
checks it against the migrations, and the generated Go is deterministic. A wrong
column name fails at `sqlc generate`, not in production, and an agent cannot
invent an ORM method that does not exist.

kchat today calls `sqlc` bare (`cd db && sqlc generate`), which needs a global
install. The scaffold pins sqlc and goose under the `tool` directive in
`go.mod` so a fresh clone needs only Go. Checked 2026-10-02: sqlc v1.31.1
builds with `CGO_ENABLED=0` (its Postgres parser runs in WebAssembly), the
directive adds about 30 lines to `go.mod` and 80 to `go.sum`, and `go tool
sqlc` compiles in under 20 seconds, once. The generated `*.sql.go` files are
committed and `bin/ci` runs `sqlc diff` so they cannot go stale.

---

## 3. What a generated app looks like

Taken from kchat's layout (`docs/STRUCTURE.md`), with everything channel-specific removed.

```
main.go                       dispatches: serve | worker | db | migrate
cli.go                        the subcommands (see §4)
docker-compose.yml            postgres on 5440, because a Postgres next door often holds 5432
bogie.toml                      layout version — which templates generated this
AGENTS.md                     conventions, commands, recipes (§7)
app/
  application.go              wiring: config, connections, controllers
  controllers/
    application.go            root Server, one NAMED field per controller
    routes.go                 the whole routing table
    public.go                 no-route fallback: a file in public/, else public/404.html (§5)
    welcome.go                the development page at /; gone once a route claims /
    <name>_controller.go      one file per controller: a <Name>Controller type, its routes, its actions
    <ns>_controllers/          one package per namespace: server.go · routes.go · <name>_controller.go …
  middlewares/                request id · logging · recover
  services/<name>/            ctx first, knows nothing about HTTP
  views/                      wire contracts; model structs never double as wire structs
  models/                     THE MODELS — imports nothing third-party (§12.10)
  jobs/                       only with --jobs: one River worker per file, typed args
config/                       encrypted credentials → validated struct, no globals
db/
  migrate/                    goose SQL, timestamped, go:embed
  queries/                    sqlc input
  sqlc/                       sqlc output, generated, never edited (package sqlc)
  adapter/                    the Store: validates, converts sqlc rows to app/models
                              (package adapter)
  seeds/                      plain Go, one function per file, re-run every
                               time db seed runs (§4.1)
public/                        404.html · 500.html, go:embedded (§5)
script/                        one-off Go scripts for `bogie runner`, each
                               `//go:build ignore` (§12.14); README.md
lib/logger/
docs/
Makefile · Dockerfile · docker-compose.yml · config/deploy.yml · .golangci.yml
```

The rules ship in `AGENTS.md` and are enforced where a linter can enforce them
(kchat `docs/STRUCTURE.md` §3):

1. `ctx context.Context` first for anything doing I/O.
2. Interfaces are declared by the consumer.
3. `app/models` imports nothing third-party.
4. Constructors return `(T, error)`; only `main` exits.
5. `*gin.Context` never travels below `app/controllers`.
6. No `util/`, `helpers/`, `common/`.

`.golangci.yml` disables ST1003 for the underscore package names, exactly as kchat does.

**`test/`, not `spec/` (changed 2026-10-24).** This section used to say the
scaffold creates no test directory, because kchat made `spec/{factories,
fixtures,support}` out of habit and never used it. The book's reference
shop (and line-connect, which does use its `spec/`) showed what that left out:
the things tests *share*. Unit and edge-case tests still sit beside the code,
no mocking library. Three things that more than one
package needs live in `test/`:

- `test/testdb`: a clean, migrated test database per test (`testdb.Store(t)`),
  and a second connection for raw SQL. One copy, where line-connect had one
  per package.
- `test/factories`: valid records with typed overrides, saved through the real
  store. Hand-written, no library (factory-go would not shrink them and adds
  reflection and a dependency).
- `test/testapp`: the real application, router and all, on the test database,
  with a request helper. `test/requests` holds the request tests built on it.

**Ginkgo and Gomega (v0.5.0).** Every test in a generated app, including the
ones the scaffold ships, is a Ginkgo v2 spec with Gomega matchers:
`Describe`/`Context`/`It`/`BeforeEach` and `Expect`, a vocabulary most
programmers have already met. Tests are in external `_test` packages
(`package adapter_test`), so they use a package the way its callers do; the
rare unexported thing they need is exported for tests only by an
`export_test.go` in the package. Each package with tests has one
`<pkg>_suite_test.go` that runs the specs and owns the shared setup as a
package variable rebuilt in a `BeforeEach`: `app` (the
whole application, `testapp.New(GinkgoT())`) in `app/controllers` and
`test/requests`, `store` (`testdb.Store(GinkgoT())`) in `db/adapter`. The
helpers in `test/` take a small `T` interface (what `GinkgoT()` and
`*testing.T` both satisfy) rather than `*testing.T`. A controller's request
tests sit beside the controller and go through the wired `Server`; there is no
fake-store controller test, and `test/requests/wiring_test.go` checks every
controller is constructed and mounted.

The order is outside in: a feature starts with a request test, and the store,
domain and service tests below cover the edge cases. Because the factories
import `db/adapter`, the store tests are `package adapter_test`. `go test`
runs one package at a time (`-p 1`) because the packages share one test
database. No fixtures directory: fixed data is seeds.

---

## 4. Two CLIs, and why

| | installed tool `bogie` | the app's own binary |
| --- | --- | --- |
| Where it runs | a developer's laptop | laptop **and** the deployed container |
| Knows about | templates, the layout, recipes (`recipe` / `r`) | config, database, the running app |
| Commands | `new`, `g`, `d` (including `g script`), `doctor`, `app:update`, the `db:*` / `credentials:*` tasks as proxies, `db:status` (read-only, in the tool), and `console` / `runner`, which generate a dev-only host and run it (§12.14) | `serve`, `worker`, `db …`, `migrate …` |

The runtime commands cannot live only in `bogie`: on a deployed host there is no
generator, but there must be a way to migrate and roll back. kchat already does
this — `docker exec <container> kchat migrate status` — because the migrations
are embedded and the binary that applies them is the only thing that can roll
them back. Shipping the goose CLI separately would carry a second copy of the
migrations and invite version skew.

So `bogie db migrate` is a thin proxy for `go run . db migrate` inside the app, and
`make db-migrate` calls the same thing. **Development runs the code production
runs** (kchat Makefile, comment above `db-create`).

`db:status` is the one database task the tool runs itself. It only reads: the
host, port and database the server would use, the Postgres version that
answered, the latest applied goose version, how many migration files are not
applied, and how many tables exist. Putting that in the app would add a
command to every binary for a question asked on a laptop. The tool opens a
read-only pgx session and resolves the URL the way `config.Load` does
(`<NAME>_ENV`, the credentials file, `DATABASE_URL` over the file, and test
from `<NAME>_TEST_DATABASE_URL` only), so it cannot point somewhere `bogie
server` would not. A generated app gains no import. The commands that change
the database stay proxies.

Seeds go through the binary too. kchat's `make db-seed` shells out to the goose
CLI with a URL pulled from a second tool, so it is the one path that can drift
from what the server resolves. `db seed` is a subcommand like the rest.

### 4.1 Seeds are plain Go, not goose

Decided 2026-10-16, superseding the first design (versioned goose SQL in
`db/seeds`, its own `seed_db_version` table, `db seed-down`). That shape
borrowed the migration mental model — a seed runs once, ever — which is the
opposite of what seeding needs: an idempotent script re-run on every
`db:seed`, relying on upserts, not a version table, to make re-running safe.

There is no mature, widely-adopted Go seeding tool to glue in instead (the
one candidate found, `2kims/peng`, is early and unproven); the ecosystem's own
answer is almost always "reuse the migration tool for seeds" (golang-migrate
wrappers, Atlas's seed-data FAQ), which is what the first design did. But
reusing goose specifically for seeds cost a second provider, a second table,
and — because goose's Go-migration support needs each one compiled in and
registered with the provider via `WithGoMigrations`, not just dropped in the
embedded directory — no path to a seed that calls real application code
without inventing another wiring marker.

So: `db/seeds/*.go`, one function per file (`bogie g seed NAME`), each
registered above `// bogie:seeds` in `db/seeds/seeds.go` the same way a
controller or job registers itself above its marker. `db seed` calls
`seeds.Run`, which runs every seed in order and stops at the first error.
Nothing is tracked in a table; idempotency is the seed's own job. This also
deletes the second goose provider, the `seed_db_version` table, and
`db seed-down` — a net simplification, not a wash.

Commands, v1:

    bogie new NAME [--db=postgres] [--jobs] [--deploy=kamal]   # --jobs adds River; no extra datastore
    bogie g migration add_slug_to_posts slug:string
    bogie g model post title:string body:text
    bogie g scaffold post title:string body:text   # model + views + a wired controller
    bogie g controller posts index show create
    bogie g service publish_post
    bogie g authentication secret|token|api_key   # a middleware on a route group, with its config
    bogie g policy post                           # authorization: one function per action, deny except the owner
    bogie g scaffold post title:string --policy   # the same, called from the service, 403 on a denial
    bogie d controller posts            # destroy what g created
    bogie server | worker | dev | test | lint
    bogie db:create | db:drop | db:prepare | db:reset | db:seed | db:status
    bogie db:migrate | db:migrate:status | db:rollback | db:migrate:redo | db:version
    bogie credentials:edit [-e production] | credentials:show
    bogie doctor                        # layout and markers intact? tools pinned?

**Spelling, decided 2026-10-02: familiar forms.** Two forms are mixed on
purpose: colons for tasks (`db:migrate`, `credentials:edit`, `app:update`) and
plain words for commands (`server`, `generate`, `new`), so the common ones are
short and nothing needs translating. The app's own binary stays a plain Go
CLI with spaces (`blog db prepare`, what `docker exec` runs), and the tool
accepts that form too. Tasks that destroy pass `--yes` on the developer's
behalf; the binary in a container
keeps asking, because there a mistake is not undoable.

Later: `g job`, `g mailer`, `app:update` (§5a), `deploy`.

Output is one line per file: `create` / `insert` / `skip` / `conflict` per file, `--pretend`
for a dry run, and never overwrite without `--force`.

---

## 5. The hard part: generators that wire

Writing a handler is easy. **Registering it is not**, because Go has no autoload.
In kchat, adding one controller touches three hand-written places:

1. `app/application.go` — constructs it, injecting its dependencies.
2. `app/controllers/application.go` — one field per sub-controller on the root `Server`.
3. `app/controllers/routes.go` — mounts it.

Worse, kchat builds the root positionally —
`controllers.NewServer(cfg, log, gw, line_controller.NewServer(...), meta_controller.NewServer(...), ...)`
— so adding a controller changes a function signature. **The scaffold must not
copy that.** The root takes named fields, so a new controller is three
independent one-line insertions.

Options considered

| Approach | For | Against |
| --- | --- | --- |
| A. AST editing (`go/ast`, `dst`) | robust to reformatting | fiddly for struct fields and composite literals; hard for agents and humans to predict |
| B. **Marker comments** | greppable, obvious, easy to test | a deleted marker breaks the generator |
| C. Generated registry file, wholly owned by bogie | never edits hand-written code | a second source of truth; regenerated files invite merge noise |

**Recommendation: B for v1.** Built 2026-10-02: `g controller` inserts one
line above each of three markers (`bogie:controllers`, `bogie:wire`,
`bogie:routes`), adds the import, and formats the file in-process with
`go/format` so the gofmt check holds; a rerun is a no-op; every marker is
checked before any file is written, so a missing one means nothing changed.
`d controller` removes the files and the lines and prunes imports the removal
left unused. `doctor` checks each marker appears exactly once and that every
`*_controllers` package is mounted. The tool's `bin/ci` generates a controller
and a service into a fresh app, runs that app's pipeline, destroys them, and
runs it again.

```go
type Server struct {
	Config *config.Config
	// bogie:controllers
}

func (s *Server) SetupRoutes(r *gin.RouterGroup) {
	// bogie:routes
}
```

`bogie g controller posts` inserts a line above each marker, idempotently. If a
marker is missing it stops and names the file — it does not guess. `bogie doctor`
checks that every marker exists exactly once. Keep C in reserve if marker drift
proves common.

**Recipe wiring slots (2026-12-21, issue #71, step 1).** Declarative recipes
will insert fenced Go (`// bogie:recipe:<name>:start` … `:end`) above
well-known markers. Three slots sit in the base templates so a recipe can
reach boot, HTTP middleware and shutdown without a new marker per recipe:
`// bogie:boot` in `NewApplication`, above the `Boot` call, with a
`bootOpts []BootOption` that recipes append to before the pool opens;
`// bogie:middleware` in `SetupRoutes`, after the core middleware and before
controller routes; `// bogie:close` in `Application.Close`, before the store
closes. `app.WithQueryObserver` (and `adapter.WithQueryObserver`) is the
generic hook a boot insert appends: a callback
`(ctx, sql, args, duration, err)` on the same pgx tracer as `WithQueryLog`,
with the statement's context so a request-scoped observer can find its
request. Bogie core names no recipe. `bogie doctor` checks each of the three
markers exactly once, and that both packages export `WithQueryObserver`.
`bogie app:update` brings the slots and the hook into an older app: the
three-way merge is enough for an untouched file, and a `Close` that already
starts with the channels hub close keeps that line and gains the marker
under it. `bogie recipe` / `bogie r` installs a recipe on top of those slots (§5c).

**Controllers and namespaces, decided 2026-10-03.** The first cut made every
controller a Go package (`posts_controller/`, one file per action). That
is not what kchat has: its `internal_controllers` holds conversations, inboxes,
messages and tags, so the package is the namespace and the file is the
controller. Bogie now maps those two things to Go's two things, and in
`g controller` a slash (or `::`) means a namespace:

- **A controller is a Go type in one file.** `bogie g controller posts
  index show` writes `app/controllers/posts_controller.go` in the `controllers`
  package: `type PostsController struct` holding its dependencies as
  consumer-declared interfaces, `SetupRoutes`, and one method per action. The
  test sits beside it. Three one-line wires as before, with no import: a
  `Posts *PostsController` field, `server.Posts = controllers.NewPostsController(log)`,
  and `s.Posts.SetupRoutes(&r.RouterGroup)`. The type is named
  `PostsController`, not `Posts`, because it matches `posts_controller.rb` one
  for one and says what the file is in a directory that also holds
  `application.go`, `routes.go` and `welcome.go`.
- **A namespace is a Go package.** `bogie g controller internal/conversations
  index show` writes `app/controllers/internal_controllers/conversations_controller.go`
  with `type ConversationsController`. If the package does not exist, the
  generator first writes its `server.go` (the namespace `Server`, one named
  field per controller above its own `// bogie:controllers`) and `routes.go`
  (the `/internal` group, where middleware the whole namespace shares goes,
  above its own `// bogie:routes`), and registers the namespace in the root
  with the three root wires. The markers nest one level; the generator checks
  the namespace's markers in the content it is about to write.
- **All construction stays in `app/application.go`.** The namespace `Server`
  is a holder plus routes. The controller's wire line is
  `server.Internal.Conversations = internal_controllers.NewConversationsController(log)`,
  inserted after the namespace's own `server.Internal = ...`, so a dependency
  is never threaded through a namespace constructor.
- **The namespace lives for its controllers.** `d controller internal/conversations`
  removes the controller and its three lines; when that leaves the package
  holding only `server.go` and `routes.go`, it removes those and the root
  registration too, since an empty namespace is an unused group variable
  that does not compile.
- **The `_controllers` suffix stays on namespace packages**, the one place the
  folder name departs from the namespace name (`admin/`). Considered and
  rejected on 2026-10-03: a plain `admin/` package is imported into
  `app/application.go` beside every service and layout package, so a
  namespace named like a service (`posts`), or `jobs`, `models`, `config`,
  collides the moment both exist, and Go's only remedy is a hand-written
  import alias on a line the generator wrote. A namespace literally called
  `internal` would also be a Go `internal/` directory, importable only from
  inside `app/controllers`, which `app/application.go` is not. The suffix
  removes both, matches kchat, and ST1003 is already off for it. One level of
  namespace in v1; a version such as `v1` is a route group inside the
  namespace's `routes.go`, as kchat's `/internal/v1` is.

**`g scaffold`, built 2026-10-03.** A scaffold for an API: the
model, the wire shapes in `app/views`, and a controller with the five
resourceful actions over the store, registered with the store passed in.
No service layer, decided the same day: a scaffold's service was two lines
per action, validate then store, which is a layer a scaffold does not need. Instead the store's create and update run the model's `Validate`,
so validation runs on save, and the controller consumes a `postsStore`
interface declared beside it (rule 2) so its test needs no database. The
model is singular and the rest plural, by convention, and that is the
one place the tool pluralizes; `g controller` uses the name as typed. A
service is for logic that is not CRUD, and `g service` is there when a
resource outgrows the store. One level: no namespace in v1, and a scaffold
over an existing model is reported as a conflict rather than merged.

**`--only` and `g scaffold_controller`, built 2026-10-28.** A scaffold takes
`--only index,show` to write just those actions: their routes, handlers,
store methods, wire shapes and request specs, and nothing another action
would need. The name follows Rails routes' `only:`. The model half is
written in full either way. `g scaffold_controller [NS/]RESOURCE` is the HTTP
half alone, for a model that already exists: the model is the last segment,
singular (`admin/categories` is the category model's controller), and its
attributes are read back from `app/models/<name>.go`, since a model is never
namespaced and the migration is no longer the source of truth once it is
edited. Types `g model` does not write are refused by name. The root
controller's wire shapes are the model's, `app/views/<table>.go`; a namespaced
controller's are its own (see "views take the prefix" below). If a controller's
views file already exists, a second run with other actions keeps it as it is
and only adds the types the new actions lack. `bogie d scaffold_controller`
removes the controller and its spec, never the model or store, and a root one
leaves its views; a namespaced one removes the views it wrote.

**Views take the prefix, built 2026-10-30 (v0.6.2).** Until v0.6.1 a namespaced
`scaffold_controller` shared the model's views file with the root controller,
so `admin/products` and `products` answered with one `ProductResponse`. A
namespace sees and writes what the public API must not (stock, an archived
marker, a cost), and a shared type makes every admin field a public one or
needs an admin-only mode. Views now follow the model: flat, with the namespace
in front. `scaffold_controller admin/products` writes
`app/views/admin_products.go` with `AdminProductRequest`, `AdminProductResponse`
and `AdminProductsResponse`, and `g scaffold admin/products` (a model of its
own, `admin_product`) writes the same file, so the two commands agree. The
JSON key of a listing stays the table (`products`). The price is two small
structs repeated when the admin shape starts out the same as the public one,
which is the cost of letting them differ. A views file is not a package: it has
no behavior to share, which is the rule that keeps models flat too.

**A namespaced scaffold, and `admin_controllers`, built 2026-10-28.** The
namespace package is plural, `app/controllers/admin_controllers/`, as every
other directory is; the singular was an inconsistency. `g scaffold admin/pages`
follows Rails: the namespace is part of the model's name, so it makes the model
`admin_page` (`app/models/admin_page.go`, table `admin_pages`, store, views and
factory all flat), and its controller is `PagesController` in the admin
package at `/admin/pages`. Only the controller gets a package, because only it
carries something the namespace owns: the route group and its middleware, which
a prefix on a file name cannot guard. A model, store or view namespaced by
folder would only duplicate the type under two names (`admin_models.Page` over
`sqlc.AdminPage`), so the prefix does that job. For the same model shared with
the public side, `g scaffold_controller admin/pages` is the command.

**`g authentication`, built 2026-10-03.** It takes a
shape, because the two reference services
needed three different things and all of them were a middleware on a route
group. `secret` is kchat's control secret: a header, constant-time
compared, with a Basic fallback for a browser, for the main app calling
this service. `token` is line-connect's user sessions, as JWT HS256 rather
than PASETO: line-connect reached for JWT every time it had to talk to
another system, and with HS256 the main app mints the token with a JWT
library and this service verifies, so users keep living there. `api_key` is
line-connect's applications table: a public prefix, a bcrypt digest, a key
shown once by `api_keys create`. Each shape writes the middleware and its
test, a `WithSecret`, `WithUser` or `WithAPIKey` group helper on the root
`Server`, and registers its config in `config/config.go` above three new
markers (`bogie:config`, `bogie:env`, `bogie:validate`): the field, the
environment override, and a check that refuses to boot in production
without the secret. The development value is written into the credentials
file by the generator, so the app boots as before; staging and production
are given theirs by hand. `api_key` also registers a subcommand in
`main.go` above `bogie:commands`, which `bogie api_keys:create NAME`
reaches through the proxy's rule that any other colon task is one of the
binary's own. Applying the guard is one edit by hand, mounting a controller
on the group instead of the router, because that line is the exposure
boundary and belongs in `routes.go` where it can be read.

**`g policy`, built 2026-11-05.** Authorization is a plain Go file, not a
framework and not a role table. `bogie g policy post` writes
`app/policies/post_policy.go`: `Post.CanIndex`, `Post.CanShow`,
`Post.CanCreate`, `Post.CanUpdate` and `Post.CanDestroy`, each
`(actor Actor, post *models.Post) bool`, and a table spec with one row per
role and action. The actions are methods on `policies.Post` so a second
model (`policies.Note.CanShow`) can share the package. `Actor` is an id and a
role string read from the request context token authentication already
fills (`middlewares.Subject`, `middlewares.Role`). The default allows only
what the actor owns (`post.UserID == actor.ID`); a role does not widen
that until a function says so. The same command writes
`app/services/posts`, which checks the policy and then the store, and
returns `policies.ErrDenied` on a refusal. `bogie g scaffold post
title:string --policy`, after `g authentication token`, writes that policy
and a controller that calls the service. `fail` maps the denial to 403 in
the same switch as 404 and 422, the route is mounted on `s.WithUser`, and
the model gains a `user_id` string when it does not have one. The body
cannot set the owner; the service stamps the actor on create. `bogie d
policy post` removes the policy, its spec and its service. A policied
scaffold's policy goes with `d scaffold`.

The file rule is one sentence: one file per controller, one package per
namespace. kchat's `conversations.go` already obeys it; "one file per
action" is gone. `doctor` checks that every `*Controller` type is constructed
and mounted, in the root or in its namespace, and that every `*_controllers`
package is.

**`public/` and the no-route chain, decided 2026-10-17.** A web app serves
`public/404.html` and `public/500.html` for a request nothing in the app
answered, even in `--api` mode: `ActionDispatch::PublicExceptions` sits below
the router and the controller stack, so this is not the Views decision
(§12.1) reopened — no template engine, no app name or other value baked in,
no `app/views` involved. The Go analogue is `public/`, go:embedded into the
binary like `db/migrate` (§5), and `app/controllers/routes.go` tries it as
one leg of a three-handler `NoRoute` chain, in order:

1. `staticFile` — a file in `public/` by its exact request path, served as
   itself, whatever it is (so a favicon or a robots.txt just works).
2. `welcome` — the development-only page at `/`, already there (§4; this
   changed what it falls through to, not what it does at `/`).
3. `notFound` — `public/404.html`, always.

A panicking handler gets `public/500.html` from `middlewares.Recover`, the
same file, outside this chain.

The one real gotcha, found by a test that only checked status codes and
missed it: in Gin, returning from a `NoRoute` handler does **not** stop the
chain by itself, only `c.Abort()` does — the engine's own driving loop calls
the next handler regardless of whether the current one answered. Without an
explicit `Abort()`, `welcome` rendering the page at `/` did not stop
`notFound` from running right after it and appending `public/404.html`
underneath the welcome page in the same response, 200 already written, Gin
logging a swallowed "wanted to override status code 200 with 404" warning
to say so. `staticFile` and `welcome` each call `c.Abort()` once they have
actually written a response; the tests assert the body does not *also*
contain the 404 page's own content, not just that the status code is right,
so this class of bug fails loudly next time.

Attribute types for `g model` / `g migration` map generator-style names to Postgres
types, keeping the `string`/`text` distinction rather than
collapsing it: `string`→`varchar` (unlimited, with no
limit), `text`→`text`, `integer`→`integer`, `bigint`→`bigint`,
`boolean`→`boolean`, `datetime`→`timestamptz`, `uuid`→`uuid`, `jsonb`→`jsonb`,
`references`→`uuid` with a foreign key. A bare field with no `:type`, as in
`g model post title`, defaults to `string`. `g model` writes the migration, a starter
`db/queries/<table>.sql` (get, list, create, update, delete), the domain type
and the store's conversion methods, and runs `sqlc generate`. Built
2026-10-02, with three rules learned on the way: every generated column is
NOT NULL with a type-appropriate default, so sqlc emits plain Go types and the
domain carries no pointers; a generator runs sqlc immediately, because the
migrations are the schema sqlc compiles against and a new file changes the
models before it is applied; and a migration's version is moved forward a
second at a time past any existing one, since goose refuses duplicates and two
generators in one second would make them. Output is pinned by golden files,
and `bin/ci` runs every generator into a fresh app and that app's pipeline.

**Hand-written store additions, decided 2026-10-17.** The store file `g
model` writes (`db/adapter/<table>.go`) is meant to be regenerated: adding a
column and rerunning `g model` rewrites it whole. A hand-written method
added straight into that file is byte-compared on the next run like any
other generated file (§4, `create`/`identical`/`conflict`/`force`) and
reported `conflict`, forcing a choice between losing the generator's new
column handling or the hand-written method. The fix needs no new mechanism:
Go merges every file in a package, so the convention is simply to put a
hand-written addition in a sibling file (`db/adapter/<table>_extra.go`, any
name not ending the generator's own suffixes), never inside the generated
one. `g model`'s conflict check then never has reason to touch it. Written
into `AGENTS.md`'s "Add a model" and "Add a query" recipes.

Templates are `go:embed`ded and rendered with `text/template`. `bogie.toml` records
the Bogie version that generated the app so a later `bogie app:update` knows what
it is upgrading from (§5a).

**Id scheme: bigint by default, uuid as an option, decided 2026-10-18.**
Every `id` column was `uuid PRIMARY KEY DEFAULT gen_random_uuid()`, unconditionally,
since the first generator. Asked "why not integer?", there was no
written answer — just a hardcoded literal in `migration.go`. The real
tradeoff: uuid avoids leaking sequence information over a public API
(`GET /orders/41` next to `/orders/42` says how many orders exist) and needs
no coordination to generate, which matters for an API-only service; integer
is the common default, and is far friendlier in a book's or a
reader's own examples (`/products/3` beats a 36-character id everywhere a
human reads it). Both are legitimate, so both are offered: `bogie new NAME
--id=bigint` (the default, an auto-incrementing `bigserial`) or `--id=uuid`. The choice is app-wide, recorded in `bogie.toml`
(`id = "bigint"`) next to the version and module path, and read back by
every later `g model`/`g scaffold`/`g authentication` and by `app:update`'s
re-render — never per-model, since a `references` column has to match
whatever its target table's own id is made of.

An app from before this setting has no `id` line in `bogie.toml`; that reads
as uuid, not the new default, since uuid is what it was always generated
with. `IDScheme` (`internal/generate/attrs.go`) centralizes everything that
differs: the id column's own SQL, what a `references` attribute becomes
(`kindFor`, replacing the old hardcoded `kinds["references"]`), the domain
type (`int64` vs `string`), the store's parse helper (`db/adapter/id.go`'s
`parseID` vs `uuid.go`'s `parseUUID`, each written only under its own
scheme via a `{{if eq .IDScheme "..."}}` guard), and the golden tests' id
literals (`IDScheme.testIDs`). One real bug surfaced building this: a
scaffolded `Update` action built `models.Post{ID: c.Param("id"), ...}`
directly from the URL string, which only ever compiled because `ID` had
always been exactly `string`. Under bigint it is not, so `Update` now loads
the record first (`GetX`, which already resolves the id correctly) and
reuses its `.ID` — a cleanup that was arguably correct under uuid too, not
just a workaround.

---

## 5a. `bogie app:update`: moving an app to a newer layout

Decided 2026-10-02. A generator can offer an update that re-runs it over the
app for the files it owns, then prompts per conflicting file. Bogie does the
same job, two differences in how.

**The name is `app:update`.** An earlier draft chose `upgrade` on the grounds
that the colon is task syntax and Bogie used spaces. That was reversed the same
day when the command surface adopted its colon-and-space spelling (§4): the
rule that holds together is one spelling everywhere.

**It is a three-way merge, not a two-way prompt.** A plain prompt does not know
what a file looked like when the generator wrote it, so every edit the user ever
made surfaces as a conflict. Bogie knows, because `bogie.toml` records the
exact version that generated the app:

| side | what it is | where it comes from |
| --- | --- | --- |
| base | what the old Bogie generated | `go run github.com/bogie-go/bogie@<old> new <name> --module=<module>` into a temp dir; no old templates shipped in the binary |
| theirs | what the current Bogie generates | the embedded templates, rendered to a temp dir |
| ours | the file on disk, with the user's edits | the app |

`git merge-file ours base theirs`, per file. A file never touched updates
silently. A file the user edited in one place while the template changed in
another merges cleanly. Only a real overlap leaves conflict markers, and the
report names those files. It does not guess, the same rule the generators
follow for a missing marker (§5).

```
bogie app:update            refuses on a dirty git tree, so the result is one reviewable diff
                            renders base and theirs, merges into ours
                            one line per file: identical / updated / merged / conflict / create
                            writes the new version to bogie.toml, then runs bogie doctor
bogie app:update --pretend  the report only; nothing written
```

Files the templates never produced are not touched, so everything `bogie g`
and the user wrote is safe by construction. That includes `config/master.key`
and `config/credentials.yml.enc`, which `new` makes outside the templates
because the key is random; `app:update` never looks at them. Templates render deterministically
from `(version, name, module)` and nothing else, which is what makes base
reproducible; `new` must never consult the clock, the environment or the
machine.

**Built 2026-10-03**, before the first tag after all: the module proxy serves
any pushed commit as a pseudo-version, so base is `go run bogie@<recorded>
new` for a development build's app too, and the first real run updated an
app from the morning's commit to the afternoon's, merging an edited
`AGENTS.md` and respecting a deleted `welcome.go`. Per file the report says
`identical`, `updated` (yours was base), `merged`, `conflict`, `create`,
`kept` (the template did not change, or you deleted the file) or `retired`
(no longer generated; left as it is). `go.mod` and `go.sum` are tidied
rather than merged, the marker is rewritten, and the credentials file and
key are never looked at. A `+dirty` recorded version cannot be served by any
proxy, and the command says so and reports two-way without writing.

**Recipe slots (2026-12-21, issue #71).** `// bogie:boot`, `// bogie:middleware`
and `// bogie:close` are template lines, so the merge adds them to a file the
user never touched. An app with channels has already changed the first line of
`Application.Close`; that overlap is resolved by keeping the hub close and
putting the marker under it (`internal/commands/update_recipes.go`). Any slot
the merge still left out is inserted the same way, and `doctor` then checks
each marker once.

**The console and runner (2026-12-10, §12.14).** The merge alone brings an
old app most of the way: for a v1.0.0 app it `create`s `app/boot.go` and
`script/README.md`, merges `app/application.go` onto `Boot`, and updates
`.gitignore`, `.dockerignore`, `AGENTS.md` and `README.md`; for an app from
the first console commit (a160fb9) it replaces `app/boot.go` (gaining
`WithLogger`) and adds `script/`. Two things a merge cannot do are done by
targeted edits (`internal/commands/update_console.go`), after the merge, in
the same report vocabulary and under `--pretend`: **(1)** `.gitignore` and
`.dockerignore` get a `.bogie/` line when, once the merge is applied, they
still have none (any of `/.bogie/`, `.bogie/`, `/.bogie`, `.bogie` counts, so
the user's spelling is kept and a run twice adds nothing; a missing file is not
created and one with conflict markers is not touched); **(2)** `go.mod`, which
is never merged, loses yaegi: its `require` line and its `tool` line, in
block or one-line form, and the comment a160fb9 wrote about it, replaced by
the current wording; everything else in the file is byte for byte as it was.
It stays, with a `skip` line, if the app's own code imports yaegi. Line edits,
not `x/mod/modfile`, since the tool has no dependency on it and the existing
`go.mod` handling here is lines too; `go mod tidy` then drops yaegi's
transitive modules from `go.sum`. If the merge leaves `app/application.go` in
conflict the report adds a hint naming what `NewApplication` must start with.
Nothing is written when base cannot be rendered (offline, or a `+dirty`
recorded version), as before. Separately, `bogie console` checks its
prerequisites before building and names the fix: no `app/boot.go`, a `Boot`
without `WithLogger`, conflict markers in it, or an app from before the v0.5.0
layout all say `run bogie app:update` (or point at the upgrade guide).

**When.** Two prerequisites landed in M5 before the tag, or the first upgrade
would have been impossible: the tool's version comes from the build, not a constant; and
`bogie.toml` records that exact version, not a separate layout number. One
version, one source of truth. Built 2026-10-03: a release build sets it with
`-ldflags -X`, a `go install module@vX.Y.Z` carries it in the build info, and
a build from a clone reports the pseudo-version Go stamps from the commit,
`v0.0.0-<date>-<commit>` (`+dirty` with uncommitted changes), so even a
development build's apps say which commit made them. A `dev` build with no tag to compare
falls back to a two-way report with every differing file marked `conflict`.

---

## 5b. `bogie model:sync`: following the schema

Decided 2026-10-29, for Chapter 14 of the book: adding a column to a model that
already exists. `bogie g migration add_role_to_users role:string` writes the
migration and nothing else, and generating the model again with `--force`
wipes `Validate` and every factory edit. One command should carry a column
through the model, the queries, the store and the factory, and keep every
hand edit.

**It is not a generator, so it is not `g`.** `g` makes files that do not exist.
This changes files that do, so it takes the colon spelling of the other
commands that act on an app: `model:sync [TABLE]`.

**The schema is read from sqlc, not guessed from a migration's name.** A reader
writes the migration by hand as often as with `g migration`, and may edit what
it generated. sqlc already compiles `db/migrate/*.sql` into a row struct per
table in `db/sqlc/models.go`, so that is the reflection, the way Rails reflects
from the database, with no database running. The sync generates it into a
scratch directory with a query of no meaning, so a query of the reader's that
names a column that is gone cannot stop the sync from learning that it is gone.

**What sqlc does not show, the migrations do.** With pgx, a nullable datetime
is the same `pgtype.Timestamptz` as a NOT NULL one, and `UNIQUE` is not in the
row type at all. A small reader of the migrations' Up parts (CREATE TABLE,
ALTER TABLE ADD, DROP and RENAME COLUMN, ALTER COLUMN SET or DROP NOT NULL,
CREATE UNIQUE INDEX on one column) answers those two questions. A column it
never saw is NOT NULL and not unique.

**It edits the model's struct, and merges the files that follow from the
columns.** For each column the model lacks it adds the field above `CreatedAt`;
for each field whose column a migration dropped or renamed away it removes the
field and the comment lines directly above it. A field with no column that no
migration ever dropped (a count or a joined name the reader added) is the
reader's and is not touched. Everything else in the file
(Validate, constants, other fields, comments) is not touched; `go/format`
realigns the struct. The queries, the store and the factory are generated for
the old columns and for the new, and merged into the reader's copy with
`git merge-file`, as `app:update` merges: a copy nobody edited is replaced, an
edit elsewhere is kept, an edit on the same lines gets conflict markers. The
"old columns" are the model's own fields, so the common ancestor is what
`g model` would have written for them.

**What it leaves alone, and says so:** `Validate`, the `*_extra` files, the
views, the controllers and the specs. The views and the controller carry the
API's JSON, which a column does not decide; the specs do not list columns. For
a removed field it lists the lines that still mention it, in the files that
mention the model's type, since the compiler will say the rest.

**Nullable columns.** Every generated column stays NOT NULL unless the attribute
says `:null` (`archived_at:datetime:null`), as Rails' `null: true` does, and a
sync finds a nullable column in whatever SQL was written. A nullable string,
number or bool is a pointer in the row and in the model; a nullable datetime is
`*time.Time` in the model through two helpers, written once to
`db/adapter/nullable.go`. A nullable uuid is not written. The factory leaves a
nullable column at NULL. A scaffold does not write nullable columns yet.

**Refuses on a dirty git tree**, so the result is one diff to review or undo.
Renames cannot be told from a drop and an add, so a rename removes the old
field and adds the new, and the reader moves what the old name carried.


## 5c. `bogie recipe`: third-party recipes

Issue #71. A recipe is a `bogie-recipe.yaml` plus `text/template` files. It
is declarative: no shell hooks, no install scripts. After `add`, the app
compiles with ordinary `go` tooling and never imports Bogie.

`bogie recipe` (alias `bogie r`) has five commands: `add`, `remove`,
`update`, `list`, `info`. A bare name is `github.com/bogie-go/<name>`; a
path with `/` is a repo URL; `./dir` or an absolute path is a local tree.
When `@ref` is omitted, the latest semver tag is used, or the default
branch if the repo has no tags.

Each insert is wrapped in `// bogie:recipe:<name>:start` …
`// bogie:recipe:<name>:end` directly above its slot (`bogie:boot`,
`bogie:wire`, `bogie:middleware`, `bogie:close`, `bogie:controllers`,
`bogie:commands`, and the rest). Imports are added and the file is run
through goimports and gofmt.

**Hybrid wiring (POC).** Slots stay the way a recipe stacks Go into the
high-traffic files. A `patches:` list is the other half: each entry names
an app file and a unified-diff template (`text/template`, so `--var` and
`.Module` work). The target needs no `bogie:` marker, which is how a
domain recipe adds a field to `config/config.go` or a line to
`.env.example`. `add` renders the stock Bogie template for that file as
Base (or the current file, when Bogie never generated it), applies the
diff to Base to make Theirs, and three-way merges Base / Ours / Theirs
with the same `git merge-file` `app:update` uses. A clean merge is
written and gofmt'd; a conflict leaves markers and never drops the
user's edits. `update` re-merges the new patch; `remove` reverse-merges
Theirs back to Base and, if the user edited the patched lines, warns and
leaves the file unless `--force`. Schema stays 1; `patches:` is optional;
there are still no shell hooks.

Installed recipes are recorded in
`bogie.recipes.yaml` beside `bogie.toml`: name, source, resolved ref,
packages, files with SHA-256 hashes, inserts, patches (target, rendered
diff, Base), and migrations.

`remove` strips the fences, reverse-merges patches, deletes unmodified
files (an edited file stays unless `--force`), leaves `db/migrate` with a
note, drops any local `replace` the install added, and runs `go mod tidy`.
`update` refreshes packages, replaces unmodified fences (or merges and
warns), three-way merges template files and patches the way `app:update`
does, and copies only migrations not already recorded.

A local recipe whose `go.mod` module path matches a `packages:` entry is
wired with `go mod edit -replace`, so an untagged tree can be installed
before the version is on the proxy. The first recipe is
`github.com/bogie-go/profiler`.

## 6. Configuration and deploy

Both are carried over from kchat unchanged in shape:

- Encrypted credentials, via `bogie-go/credentials`. The
  `<NAME>_ENV` closed set controls behaviour; `<NAME>_CREDENTIALS` selects
  *which* credentials file, so staging is "production strictness, staging
  secrets"; `<NAME>_MASTER_KEY` carries the key into a container. Keys are
  gitignored. Every file is flat with one section named after the app, whose
  keys give the environment-variable names. **Test never reads a credentials
  file** (decided 2026-10-02): it runs from defaults and the environment, so
  tests need nobody's secrets, `bin/ci` needs no key, and a store test can
  never open the development database. `bogie new` generates
  `config/master.key` and a sealed development file; staging and production
  files are made by `make credentials ENV=<name>` when someone first needs
  them, so the development key opens nothing else.
- Kamal 2. `config/deploy.yml` is staging; production is an overlay reached with
  `-d production`. The container migrates itself at boot.

kchat's own note applies: an edit to `deploy.yml` without a matching edit to the
overlay changes both. The generated `deploy.yml` says so in a comment.

`bogie-go/credentials` is our own library. Publishing bogie means it must be
public, versioned and maintained, or replaced. See §12.

---

## 7. Agent-first

The generated app is read and edited mostly by agents, so the instructions are a
deliverable, not an afterthought.

- **`AGENTS.md`** (with `CLAUDE.md` as a symlink or one-line include): the six
  rules, the commands, the layout, and a short recipe per task — *add an
  endpoint, add a table, add a job, add a channel adapter* — each of which starts
  with "run `bogie g …`".
- **Generators are the deterministic path.** An agent that runs `bogie g
  controller` gets the registration right every time; one that hand-writes a
  controller has to rediscover it.
- **Guardrails fail loudly**: `sqlc generate` in CI, `golangci-lint`, `go vet`,
  `bogie doctor`, and a test that fails if a controller is not registered.
- **Decisions are written down where they'd be found.** kchat's CLAUDE.md records
  the case of a nil-guard that exists for one reason and silently serves another.
  The template comments should name what a line is *for*.

Andurel ships an agent `skill` subcommand for the same reason; worth comparing
notes rather than reinventing.

---

## 8. Testing the tool itself

1. **Golden files** for each generator: given `g controller posts index show`,
   the produced tree and every inserted line match a checked-in expectation.
2. **A scaffold step in `bin/ci`**: run `bogie new`, then run the generated
   app's own `bin/ci` (`go build`, `go vet`, `golangci-lint`, `go test`, and
   later `sqlc generate` against a real Postgres), then start it and ask for
   `/healthz`; later, `bogie g` of every generator followed by the same. This
   is what stops templates rotting.

   **CI runs locally, not on a hosted runner.** CI is
   `bin/ci`, a script that runs every check on the developer's machine, with
   `gh signoff` recording a green run as a commit status that branch
   protection can require. The tool has a `bin/ci`, every
   generated app ships one, and there is no `.github/workflows`. The one tool
   Go does not bring with it, golangci-lint, is looked for on PATH and its
   absence fails the step loudly rather than skipping it.
3. **Marker-removal tests**: delete each marker, expect a named error and no
   partial write.
4. **A recipe step in `bin/ci`**: a fresh app, `bogie r add` of a local
   profiler checkout, the app's own tests, `/__profiler` answering, then
   `update` and `remove`, and `go.mod` without the recipe package.

---

## 9. Extracting from kchat and line-connect

kchat is the reference implementation, not the template. Extraction is pinned
to kchat commit `485b80f` (2026-09-14) so the M4 diff has a fixed target; kchat
keeps moving. Reviewed 2026-09-30 against that commit, these are the findings
the scaffold fixes rather than copies:

- **Positional root wiring.** `controllers.NewServer` takes five controllers
  as ordered arguments (`app/application.go`, `app/controllers/application.go`).
  Adding one changes a signature. Scaffold: named fields plus markers (§5).
- **`spec/` is empty** (three `.gitkeep`s). Scaffold: no `spec/` (§3).
- **Seeds bypass the binary.** Scaffold: `db seed` subcommand (§4).
- **sqlc is a global install.** goose and credentials are already under the
  `tool` directive; sqlc is not. Scaffold: pin all three.
- **The README drifted from the code within two days** (describes `cmd/` and
  `internal/`, says "no `app/`"; the code has used `app/` since the first
  commit). This is the drift `AGENTS.md` plus `bogie doctor` exist to prevent.
- **`config.Load` already runs env-only** when no credentials file exists
  (`source = "environment only (no credentials file)"`), so §12.3 is mostly
  answered.

A second repository, **line-connect** (`klangtech/line-connect/backend`,
~1,070 commits), has asynq jobs in production and was the candidate source for
`app/jobs`. Reviewed 2026-09-30: what is worth keeping is the *shape*, one
`task_<name>.go` per task, `schedule_<name>.go` for periodic work, a worker
heartbeat, and a `critical` queue above `default`. What is not worth keeping
is the code: a `TaskDistributor` interface with one method per task, a
`TaskProcessor` interface with one method per task, hand-written JSON
marshalling in every task, zerolog, and a `log.Fatal` in a constructor. That
boilerplate is what asynq's untyped `[]byte` payload invites, and it is the
reason jobs moved to River (§12.2). The scaffold ports the shape, not the code.

Extraction, in order:

1. Copy the skeleton: `config`, `lib/logger`, `app/services/database`,
   `app/services/migrate`, `app/middlewares`, `cli.go`, the Makefile, the
   Dockerfile, the Kamal files.
2. Strip everything channel-shaped: LINE, Meta, `omnichat`, gateway, bus, media,
   templates, ingest.
3. ~~Keep one small example resource end to end — migration, query, model,
   service, controller, test — so a new app has a working shape to copy.~~
   Reversed 2026-10-03: `bogie new` makes an empty app.
   The example made every new app start by deleting three things, and its
   seed outlived `d model post`, which broke `db:prepare` on the emptied
   app. The working shape now comes from the generators themselves, and
   `bin/ci` proves it by generating a model, a model that references it, a
   migration, a controller, a namespace and a service into a fresh app and
   running that app's pipeline, then destroying them all and running it
   again. An app with no models compiles and serves: `db.Migrations` embeds
   the directory with `all:`, the app's `bin/ci` and `make sqlc` skip sqlc
   when `db/queries` is empty, and the tool's `g model` runs sqlc as soon as
   there is a query file.
4. Turn the positional root wiring into named fields with markers (§5).
5. Convert the global `sqlc` install to a pinned tool.
6. Add River behind `--jobs`: one `river.Worker[Args]` per file in
   `app/jobs`, registered on the `river.Workers` bundle with a
   `// bogie:jobs` marker, and `worker` as a role of the app binary exactly
   as kchat does. `g job send_welcome` writes the args struct, the worker, a
   test, and the registration line. Built 2026-10-02. River's schema is
   applied by `migrate` through `rivermigrate` rather than copied into
   `db/migrate` as first planned: River versions its own tables in
   `river_migration` and ships the SQL with the library, so a River upgrade
   brings its schema change with it instead of needing a hand-copied
   migration. The web process holds a client it never starts, so it only
   inserts; the worker process starts the same client. River v0.48.0.
6a. **`g job` on an app with no jobs adds them first.** Built 2026-10-04,
    once the asymmetry was noticed: `--jobs` is opt-in at `new` time, but
    there was no way back in short of hand-copying nine files. `g job`
    renders the app twice, Jobs false and Jobs true, and merges the
    difference into the app exactly as `app:update` merges a version
    change — base and theirs now vary `Jobs` instead of (or alongside) the
    recorded version. Only the files `--jobs` touches ever differ between
    the two renders, so only those show up as anything but identical, and a
    file the user has already edited merges rather than being overwritten.
    Refuses, as `app:update` does, on a dirty git tree, since it touches
    several files in one diff; also refuses an app not yet brought to this
    bogie's version, since base would otherwise be rendered from the wrong
    templates and every unrelated template change since would show up as
    noise in what is meant to be a jobs-only diff. Caught on a scaffolded app
    that already had generators run on it, not a bare one: two of theirs's
    lines land at an anchor another generator also writes to (the next
    import after `app/controllers`, and the command map above
    `bogie:commands`, which gofmt column-aligns, so even an untouched entry's
    spacing shifts once a longer key joins) — a blind 3-way merge cannot
    tell two independent insertions apart there, so those two lines are
    stripped out of theirs before merging and added back afterwards through
    the same marker mechanism (`markers.Insert`, `markers.AddImport`) every
    other generator already uses for exactly this. Chasing it down also
    surfaced a real, independent bug in `markers.PruneImports`: it named a
    versioned import (`.../pgx/v5`) by its last path segment ("v5") rather
    than the package's actual name ("pgx"), so destroying any controller or
    service on a --jobs app silently deleted the still-used pgx import and
    broke the build. Fixed the same day: a last segment matching `v[0-9]+`
    is skipped in favor of the segment before it.
    The alternative considered to all of this was flipping the default to
    jobs-on with `--no-jobs` to opt out, rejected because it taxes every app
    with the worker role and River's dependencies for a problem that was
    really "no way back",
    not "the wrong default."
6b. **Periodic jobs, in `config/recurring.yml`.** Decided 2026-12-13 for
    v1.2.1 (issue #65), superseding the v0.7.0 shape that wrote each schedule
    into Go. A `--jobs` app keeps its schedules where Rails 8 (Solid Queue)
    does, in `config/recurring.yml`, keyed by environment:

        production:
          daily_digest:
            cron: "0 9 * * *"
          cleanup_sessions:
            interval: 15m
          us_daily_digest:
            job: daily_digest
            cron: "CRON_TZ=America/New_York 0 9 * * *"
            run_on_start: true

    The top-level keys are a closed set, the same three as `config.Env`
    (development, test, production); anything else (`prod:`, `staging:`)
    refuses to boot rather than silently never running. Staging is
    `<APP>_ENV=production`, so it runs `production:`. An entry has exactly
    one of `cron` (robfig/cron's `ParseStandard`: five fields, `@daily`,
    or a `CRON_TZ=` prefix) and `interval` (a positive Go duration, as
    `river.PeriodicInterval`), an optional `job` (the kind to enqueue,
    default the entry's name) and an optional `run_on_start` (default
    false: a deploy or a new leader does not enqueue one on election). The
    entry's name is the periodic job's River `ID`.

    `add[T]` in `app/jobs/jobs.go` records each registered worker's
    `Kind()`, so every job is schedulable from the file with no per-job
    code. `jobs.LoadRecurring(path, env)` in `app/jobs/recurring.go`
    validates every section, not only the running one (an unknown field or
    environment, an unregistered job, both or neither of cron and interval,
    a bad cron or duration, malformed YAML), and returns the running
    environment's periodic jobs; a missing file or section is none.
    `app/application.go` appends them to the `periodic` that
    `jobs.Workers` still returns (its three values are part of the 1.x
    promise and printed in the Bogie Book), so a schedule written in Go
    keeps working beside the file, and returns any error from
    `NewApplication`: a bad file refuses to boot, as a bad setting does. The
    path is `recurring.yml` in `<APP>_CONFIG_DIR` or `config`, as
    `config.Load` reads, which is `/app/config` in the image.
    `app/jobs/jobs_test.go`, beside its one call to `Workers`, loads the app's own file in every
    environment, so a typo under `production:` fails `go test` on a laptop.

    `bogie g job NAME --every CRON` or `--interval DURATION` (exclusive,
    validated before anything is written) writes the same plain job as
    without, and appends an entry under `production:` only, as text, so
    the file's comments survive; development runs a schedule when someone
    copies it there on purpose. `bogie d job NAME` removes every entry named
    NAME or with `job: NAME`, in any section, and still removes the
    `periodic = append(periodic, NamePeriodic())` line an app from before
    v1.2.1 has. `--pretend` writes nothing, including the `--jobs` wiring a
    first job would add. River's periodic-job docs say insertion is performed
    by the cluster's elected leader, one per database and schema, so several
    workers do not each enqueue a copy; the schedule is in memory on that
    leader, and a restart can skip a run.
7. **Later:** regenerate a clean app with the tool and diff it against kchat.

**Done 2026-10-03 (M4).** `bogie new kchat --module=github.com/klangtech/kchat
--jobs` against commit `485b80f`, skeleton file by skeleton file. Findings:

- **The deploy half was missing.** §3 and §6 promised a Dockerfile and
  Kamal config and the templates had neither; `bin/ci` never noticed
  because nothing built an image. Added, ported from kchat: `Dockerfile`
  (one image, every role, no CMD, the schema inside), `.dockerignore` (keys
  never enter the context), `config/deploy.yml` as staging with
  `deploy.production.yml` as the overlay, and `.kamal/secrets` reading the
  key from disk and the registry password from the credentials through the
  pinned tool. `--jobs` adds the `job` role as the same image run as
  `worker`. The tool's `bin/ci` now builds the image from a fresh app and
  checks it carries the credentials and not the key.
- **The logger names the service.** kchat's `.With("service", "kchat")` is
  what tells its lines from the main app's in a shared shipper. Adopted.
- **The rest of the diff is what the extraction intended:** named fields
  and markers instead of positional wiring, seeds through the binary (a
  second goose provider with its own version table at the time of this
  review; superseded by plain Go seeds, §4.1), River's schema at
  boot, a bounded boot migration, `--help` on the binary. kchat's
  `APP_ENV` is `<NAME>_CREDENTIALS` here (§6, decided). Not adopted:
  kchat's `mise.toml` (the Go version is `go.mod`'s), its `script/`
  helpers (product-specific), and its `spec/` (§3).
- **What kchat would gain from the tool**, for when it is regenerated for
  real: the markers and `doctor`, `db seed` through the binary, pinned
  sqlc, River in place of asynq (§12.2), and the `internal_controllers`
  namespace maps straight onto `g controller internal/...` with one file
  per controller, which its `conversations.go` already is.
   Where they disagree, one of them is wrong.

Do this in the new repository, not in kchat or line-connect. Both keep shipping.

---

## 10. Prior art

Found by search on 2026-09-28, rechecked 2026-09-30. Not audited; star counts
and details are as reported by GitHub and package pages at the time.

| Project | Shape | Why not join it |
| --- | --- | --- |
| [Andurel](https://github.com/mbvlabs/andurel) | scaffold-only, v2, `new`/`generate`/`db`/`doctor`/`upgrade`/`skill`, JSON discovery, ships an `AGENTS.md`; MIT; 224 stars, one maintainer, five commits on 2026-09-29 alone | Full-stack and heavy: Echo, Uber Fx DI, Templ + Datastar or Inertia with React/Vue/Svelte, River, Tailwind, its own typed-SQL tool. Owns the "full-stack Go framework for humans and agents" slot. A team that already has a web app does not want a second full-stack framework. |
| [go-blueprint](https://github.com/Melkeydev/go-blueprint) | `create` only; 9,000 stars | Proves demand for `new`. No generators, no wiring, no agent layer. |
| [goforge](https://github.com/VictorTarnovski/goforge) | `new` + `generate domain` with auto-wiring, `.agents/rules`, `AGENTS.md`; 0 stars, 4 commits | Nearly our thesis, `internal/` layout, Cobra, OIDC. Evidence the idea is in the air and that shipping it quietly gets nothing. |
| [Buffalo](https://github.com/gobuffalo/buffalo) | full framework with its own runtime, ORM and templates | Wrong shape. |
| [Goravel](https://github.com/goravel/goravel) | Laravel clone | Wrong audience. |
| [Gon](https://github.com/mickamy/gon) | `g scaffold` only, clean architecture, Echo | Generators only; no `new`. |
| geng | Nest-inspired generator for Gin apps | Same router, different model; **not yet read**. |
| Autostrada, go-web-scaffold | project scaffolds | Different shape; **not yet read**. |

Worth borrowing from Andurel: `doctor`, `upgrade`, the agent skill, and a lock
file recording the generator version (`bogie.toml`).

Worth reading before building: geng, since it targets Gin, and Autostrada.

Positioning: **a Go API service, from zero to production.** Not "a full-stack
Go framework"; Andurel holds that and does it well. Bogie competes on being
thin, API-only, and on decisions already made. Every feature Andurel has and Bogie drops is
a point in Bogie's favour, not against it.

---

## 11. Naming

**Chosen: Bogie.** Decided 2026-09-28.

A bogie (pronounced "BOH-gee"; American English: *truck*) is the wheeled frame
with axles and suspension under a locomotive, carriage or wagon. The car body
sits on it and it carries the weight along the track, pivoting so a long car can
follow a curve. That is the tool's job: the frame that lets a Go service run on
a standard track. It also continues the railway naming of Cargo and Loco.

    bogie new blog

Why it won

- Five letters, distinctive, and the only candidate that literally rides a track.
- The registries were clear when checked on 2026-09-28: no Homebrew formula, and
  on pkg.go.dev only an abandoned 2017 CLI (`sethpollack/bogie`, v0.0.6) and
  unrelated packages.

Reserved

- **GitHub org: `bogie-go`.** Claimed 2026-09-29 (the user `bogie` was taken by
  an unrelated individual). Repository will be `github.com/bogie-go/bogie`.
- **Domain: `bogie-go.com`.** Confirmed available 2026-09-29, not yet
  registered. Chosen over `.org` (also available) because `.com` is what people
  type by default and carries no nonprofit/foundation connotation. `.dev` is
  worth grabbing too if available, as a redirect — more idiomatic for a dev
  tool but not required.

Still to do before announcing

- **Register the domain** before someone else does.
- **RubyGems.** A gem named `bogie` exists (v0.1.0, May 2024, ~35k downloads,
  MIT; its repository returned 404 when checked, so what it does is unknown).
  Not a conflict for a Go tool, but a Ruby developer searching for "bogie" may
  land on it. Look at what it is before the first release.

Costs to accept

- "Bogie" reads as "bogey" — a golf score over par, an unidentified aircraft, or
  British slang for something unwanted. In railway English the spelling is
  *bogie*, and people will misspell it.
- Outside Britain few people know the railway meaning. Explain it once, in the
  README's first paragraph.

Rejected, with reasons

| Name | Why |
| --- | --- |
| `gor` (working name) | GoReplay's binary is `gor`, and the project is commonly called "Gor"; a well-known Ruby screencast site already uses a similar name |
| Gauge | ThoughtWorks test-automation tool, binary `gauge` |
| Gantry | an existing Go CLI |
| Gails | an old Go package, one letter from Grails |
| Loco | the Rust equivalent of this project |
| Spur | Spur Intelligence's Go CLI uses the binary `spur`; Rancher has a `spur` CLI library |

Considered but not checked: **Sleeper** (the beam under the rails, which is the
best metaphor for a scaffold, but a common word), **Ballast**, **Turnout**,
**Roundhouse**.

---

## 12. Open questions and risks

1. **Views.** ~~Open~~ **Decided 2026-09-30: API-only.** No HTML in v1. Whatever
   renders calls the service; that is the whole premise.
2. **Jobs.** ~~Open~~ **Decided 2026-09-30: River, opt-in via `--jobs`.**
   asynq (v0.26.0, 2026-02) and River (release 2026-08-31, 4.6k stars) are
   both maintained. River wins on the tool's own principles:
   - **Postgres-only is already decided (§12.4).** River uses the pgx/v5 pool
     the app already has. asynq adds Redis: a Kamal accessory, a URL in
     credentials, a second thing to be down.
   - **Transactional enqueue** is what a Postgres-backed queue is for:
     the job row commits with the business row or
     not at all. With Redis the enqueue can race the commit.
   - **Typed args via generics** (`river.Worker[SendWelcomeArgs]`) remove the
     marshal/unmarshal and interface-per-task boilerplate that line-connect's
     asynq layer needed (§9). Less code for an agent to get wrong.
   - Andurel chose River too. Weak evidence on its own, but it means the
     ecosystem is converging and examples are easy to find.
   Costs accepted: River is younger (2023); it needs its own tables, shipped
   as the scaffold's first goose migration; it polls Postgres, which is fine
   at the scale a side service runs at; it has no asynqmon, but
   River UI exists. Revisit only if a deployment needs Redis-class throughput.
3. **`bogie-go/credentials`.** ~~Open~~ **Decided 2026-10-02.** The library
   moved from `roonglit/credentials` into the `bogie-go` organisation and is
   public, tagged v1.5.0 under the new path with the code unchanged from
   1.4.0. Named in the plural because the task is `credentials:edit`
   and the file is `credentials.yml.enc`, and so is the package and command inside it.
   `config.Load` already falls back to environment-only when no file exists,
   so credentials ship as the default and env-only is documented.
4. **Postgres-only.** sqlc supports others, but goose dialects, type mapping and
   tests multiply. Postgres only in v1.

   **SQLite, considered and declined 2026-10-03.** Some frameworks default to
   SQLite, so the question will come up again; this is why the answer is
   still no. The database is wired in nine places, and SQLite changes every
   one: the driver (`modernc.org/sqlite` over `database/sql` instead of a
   pgx pool), `DATABASE_URL` becoming a file per environment under
   `storage/`, `db create` and `db drop` becoming file operations, the sqlc
   engine, a second column in the `g model` type table (`uuid` as `TEXT`
   with the id made in Go since there is no `gen_random_uuid()`, `datetime`
   as ISO text with `_time_format` on the connection, `jsonb` as `TEXT`,
   booleans as integers), store methods without `pgtype`, the test store's
   `TRUNCATE ... CASCADE` becoming `DELETE FROM`, Kamal needing a volume
   and a single replica, and `bin/ci` scaffolding a third app. All of that
   is tractable. What decides it is jobs: River's SQLite driver, added in
   v0.23, is described by River as an early preview with little real-world
   use that wants a pool of one connection, so `--jobs` would have to
   refuse SQLite or ship on a preview. Bogie's premise is a service that runs next
   to an app that already uses Postgres, and the thing that service
   most often exists for, a queue, a webhook receiver, a socket gateway, is
   the thing SQLite serves least well. So Postgres stays the only database
   until River calls its SQLite driver stable, and then it comes in as
   `bogie new NAME --database=sqlite3`, with Postgres
   still the default. Not before.
5. **Gin's future.** A single dependency behind the controller layer, and rule 5
   keeps it there, so swapping is contained. Confirm the layer holds in the scaffold.
6. **Template drift.** Mitigated by §8.2; only if that job actually runs on every change.
7. **Scope creep.** The list of missing framework features is endless. Each addition
   should pass: is there an ecosystem tool? If yes, wire it; if no, is the gap
   large enough to be worth owning?
8. **Telemetry.** None. State it in the README; an install-and-run tool that
   phones home costs trust.
9. **License and governance.** MIT, single maintainer initially. Say so.
10. **The domain package name.** ~~Open~~ **Decided 2026-09-30: `app/domain/`,
    fixed.** kchat calls it `app/omnichat`, a product name no generated app
    would share. A fixed name is greppable, the templates never need the app
    name, and the generators always know where the domain lives.
    **Renamed 2026-10-27: `app/models/`, still fixed.** It is the usual word for
    the types and their `Validate`. The layer that used to be
    `app/models` (the Store, between those types and sqlc) is now
    `db/adapter`, and sqlc writes only `db/sqlc`.
11. **Migrate at boot.** ~~Open~~ **Decided 2026-10-02: on by default,
    `<NAME>_MIGRATE_AT_BOOT=false` to disable.** kchat applies migrations
    before opening the pool. goose holds a Postgres advisory lock for the
    run, so two containers booting together serialise rather than race; the
    second finds nothing to do. The flag exists for a deployment that
    migrates from one place on purpose. The run is capped at two minutes so
    a stuck lock fails a deploy loudly instead of hanging it.
12. **Live reload.** ~~Open~~ **Decided 2026-10-06: Air, in development
    only, behind `bogie server` and `bogie worker`.** A dev server
    in Go is a watcher that rebuilds and restarts. Air is the
    ecosystem tool (`go get -tool github.com/air-verse/air`), so it is glue
    rather than a gap, pinned in the app's own `go.mod` next to goose and
    sqlc. `.air.toml` ships with the app; its presence is the switch, so
    deleting it returns `bogie server` to a plain `go run . serve`, and
    `make server` never reloads at all. Three settings are load-bearing and
    were each confirmed against a running app:
    - `send_interrupt = true`, because the app drains in-flight requests and
      closes its pool on signal and Air's default `SIGKILL` skips both.
    - `stop_on_error = true`, because with `false` Air re-runs the *stale*
      binary: the port answers while serving code that is no longer on disk,
      which is indistinguishable from a successful reload.
    - `exclude_dir` includes `db/queries`, sqlc's input rather than its
      output; watching it rebuilds against half-generated models the moment
      `bogie g model` writes a query file.

    The worker reuses the one config with `--build.cmd`, `--build.full_bin`
    and `--build.log` overrides pointed at `tmp/<name>-worker`, so the two
    roles cannot race on one binary path and there is no second file to
    drift. Reload is skipped when args are given (`bogie server --help` is a
    question, not the development loop) and whenever `<PREFIX>_ENV` is
    anything but development, read from the same variable the app reads so
    the two can never disagree.

    **Foreman is not adopted**, as issue #11 proposed it: it is a Ruby gem,
    and a fresh clone must need only Go.

13. **`bin/dev` and `Procfile.dev`.** **Decided 2026-12-12 (issue #63): goreman,
    pinned as a `tool` dep, on a `Procfile.dev` that every app has; `bin/dev` and
    `bogie dev` run it.** The direction (Mac) was that Bogie is a generator and
    should wire a tool that exists rather than write a process runner. An
    earlier attempt with hivemind (2026-10-06) was withdrawn; its record is kept
    below because it is why `bin/ci` now stops `bin/dev` repeatedly and looks for
    what is left.

    **What ships.** `Procfile.dev` in every app (`web: bogie server`, and
    `worker: bogie worker` with `--jobs`, or when `g job` enables jobs later: the
    line is appended to the file as it is, once, never merged, since the file is
    the developer's); `bin/dev` (`exec go tool goreman -f Procfile.dev
    -rpc-server=false start "$@"`); `bogie dev [FLAGS] [PROCESS...]`, a proxy like
    `server`, run under the same signal forwarder, that sorts goreman's flags
    from the process names; `github.com/mattn/goreman v0.3.19` under the `tool`
    directive (never imported, so never compiled into the binary); `Procfile.dev`
    in `.dockerignore` (`bin/` was already there); a doctor check for the tool where
    a `Procfile.dev` is; and `app:update` brings both files and `go get -tool`s
    goreman into an older app.

    **Two choices made on purpose.** `-rpc-server=false`: goreman otherwise
    listens on §0.0.0.0:8555` for start and stop commands from anyone on the
    network, and two apps started together fight over the port; nothing Bogie
    does uses it. And goreman's habit of setting `PORT` (5000, 5100, ...) in each
    process is left alone: the app reads `SERVER_ADDR`, not `PORT`.

    **Why it differs from the hivemind attempt.** There the signal was lost
    inside Air and the binary was orphaned. Goreman also starts each process in
    a group of its own, but `bogie server` and `bogie worker` forward a stop to
    the whole group of the Air they run (`runStoppable`), so Air and the binary
    it built are interrupted together. That was measured rather than assumed:
    12 of 12 Ctrl-C cycles through a real pty stopped in under a second with
    nothing left, and `bin/ci` runs five more (SIGINT to the group four times,
    SIGTERM to `bin/dev` alone once), then `bogie dev`, checking by working
    directory that no Air, binary or port survives. If that step ever flakes,
    the rate belongs here.

    **The hivemind attempt, kept.** The design was right and the implementation worked; it is the shutdown that
    does not, and the measurements are here so the next attempt starts from
    them rather than repeating them.

    What was built: `bin/dev` and `Procfile.dev`, both `{{if .Jobs}}`, two
    Air instances (one per role, the worker pointed at its own binary), with
    hivemind pinned as a `tool` dep. It started both processes, reloaded
    each independently, and cost four modules with no version change to
    anything the app already had.

    **Why it was withdrawn.** Ctrl-C leaves a process running, permanently,
    about one time in eight. Hivemind puts each child in its own process
    group, so the app never receives the terminal's SIGINT directly and
    depends on Air forwarding it; Air logs `Interrupting...`, sometimes
    never finishes, hivemind kills Air at its timeout, and the binary Air
    built is orphaned. It then holds the port, so the next `bin/dev` cannot
    start. Measured over repeated start/stop cycles:

    | how it was stopped | failed |
    | --- | --- |
    | `kill -INT`, detached, no tty | 1 in 3 |
    | the same, with `exec` collapsing the shell layers | 6 in 10 |
    | **a real Ctrl-C through a tty (tmux)** | **1 in 8** |

    Two things to carry forward. `exec` is **not** the fix: removing the
    `sh -c` layers between hivemind, Air and the binary made it worse, not
    better, so the signal is being lost inside Air rather than in a shell.
    And a test that signals a detached process with no controlling terminal
    over-reports this roughly threefold, because hivemind is pty-based: any
    future attempt has to be driven through a real tty to mean anything.

    This is why `bogie server` is unaffected and shipped: run in a terminal,
    Ctrl-C signals the whole foreground group — `bogie`, `go tool`, Air
    **and** the binary — so the app is interrupted directly rather than
    through Air, and it drains every time.

    A next attempt could have `bin/dev` clean up after the runner, since it
    is our script: run hivemind as a child rather than `exec`ing it, and
    trap EXIT to kill any surviving binary under `tmp/`. That is a
    workaround for an unexplained hang, not a fix, and it needs ten or more
    tty-driven cycles before it is believable.

    **Foreman stays declined** regardless: it is a Ruby gem, and a fresh
    clone must need only Go. **overmind** needs tmux, which cannot come from
    `go get -tool`. Running the server and the worker together is two
    terminals, as it was before. `bin/setup` and the connection-refused hint
    remain the open half of issue #11.

14. **Console and runner.** **Decided 2026-12-10 (issue #48), reversing the
    old "won't fix: a console" line: `bogie console` (alias `bogie c`) on
    yaegi v0.16.3, and `bogie runner FILE` as the compiled fallback.** The
    direction (Mac, 2026-12-09) was that the console should feel like Rails
    by putting the **store** in front: `ctx` and `s` are loaded, so
    `s.CreatePost(ctx, models.Post{Title: "Hi"})` is the whole session. The
    store API is exactly what `g model` writes (string ids, a limit on
    `ListPosts`); nothing about the console changes a generated signature.
    A throwaway PoC (2026-12-09) established what follows.

    - **The tool cannot host the app's code.** An interpreter can only call
      Go that was compiled into its own binary, and the installed `bogie`
      does not contain the app. So `bogie console` generates a host `main`
      inside the app's module, under `.bogie/console/` (gitignored, in
      `.dockerignore`, skipped by `./...`), builds it and runs it. That keeps
      the *Two CLIs* rule (§4): the tool generates and execs it, and the
      app's own binary gains no `console` subcommand, so the interpreter is never
      linked into what is deployed. `bogie runner` is the same mechanism
      without the interpreter: it wraps a file (by convention one in
      `script/`) in a temporary `main`
      (`.bogie/runner-*`, removed afterwards) and `go run`s it, so generics,
      `slices`, `maps` and iterators all work, at about 0.8 s warm and 5.7 s
      cold. It is not interactive.
    - **One boot.** `app/boot.go` (`app.Boot`) loads the config, migrates at
      boot when configured, wraps failures in `database.Hint` and opens the
      store. `NewApplication`, the runner and the console all start there, so
      they cannot wire the app three different ways.
    - **The console's libraries live in the host's own module, not in the
      app's `go.mod`.** The interpreter (yaegi) and the line editor
      (reeflective/readline) are only ever imported by the generated host, so
      they must not be able to reach the deployed binary and must survive
      `go mod tidy` in a fresh clone, where the gitignored `.bogie/` does not
      exist. A library with no command cannot be a `tool`, and a plain
      `require` with no importer is dropped by `tidy` in a clone. So
      `.bogie/console/` is a **nested module** (`bogie.local/console`, from
      `templates/dev/console_go.mod.tmpl`) that requires yaegi and readline at
      versions pinned in the *tool* (`yaegiVersion`, `readlineVersion` in
      `internal/commands/console.go`), `replace`s the app with `../..`, and
      carries yaegi as its own `tool` for `extract`. The app's `go.mod` and
      `go.sum` never mention either library (yaegi's earlier `tool` line is
      gone), so `go mod tidy` there is stable with or without `.bogie/`
      (checked on a plain and a `--jobs` app), `go list -deps .` and `go
      version -m` on the built binary show neither, and a nested module is
      invisible to the app's `./...`. The host imports `{{module}}/app`,
      `app/models` and `db/*`, none of them `internal/`, so the replace works
      across the module boundary. Cost: the first `bogie console` runs `go mod
      tidy` in the host and fetches the two libraries (network once, then the
      module cache); bumping a pin is a release of the tool, not an
      `app:update`. Alternatives rejected: `go get` into the app on demand
      (rewrites a committed file, and `tidy` in a clone removes it again), a
      `tools.go` with a build tag (interpreter and editor code in the committed
      tree and in every `go vet`), and a fake `tool` (`go tool` needs a `main`
      package, and readline has none).
    - **The line editor is reeflective/readline v1.3.0.** Wanted: history
      that persists, emacs keys (Up/Down, Left/Right, Ctrl-A, Ctrl-E), pure Go
      without cgo, Windows, and a hook for colors while typing. liner (v1.2.3,
      Oct 2026) is the lightest and the most careful at a terminal, but has no
      highlighting hook; chzyer/readline has a Painter but was last released in
      2022, and its fork ergochat/readline (v0.1.3, Sep 2024) keeps the Painter
      but has been quiet since; reeflective (Jul 2026) has
      `SyntaxHighlighter`, history sources, `inputrc` support, Windows, and is
      maintained. Its costs are noted, not hidden: it asks the terminal for
      the cursor position (`ESC[6n`) as it draws, so on a terminal that does
      not answer it would wait, and it sets the cursor shape; and its history
      file is JSON lines (`.bogie/console_history`, one line per accepted
      input, so a multi-line function is several entries). The loop keeps
      its own continuation prompt (`. `) and reads one line at a time through
      a `LineReader`; the library is the host's adapter and the loop in
      `templates/console/repl.go` still imports only the standard library.
      Piped input never touches it.
    - **Colors and editing follow the terminal, decided in one tested
      function** (`console.Plan`): the editor only when stdin and stdout are
      terminals and `TERM` is not `dumb`; colors only with the editor and
      only when `NO_COLOR` is empty or unset (any non-empty value turns them
      off and keeps the editing). Piped or redirected, the session is the
      same bytes as before, no escape codes, which `bin/ci` relies on and
      checks. Colors come from a small `go/scanner` tokenizer
      (`templates/console/highlight.go`: keywords, strings and runes, numbers,
      comments, `true`/`false`/`nil` and a few predeclared types) used twice:
      live in the input line, and on the `%#v` text of a value, which is Go
      syntax. chroma would have looked richer and cost a dependency larger
      than the console; the tokenizer is 80 lines, never fails on half-typed
      input, and its output with the escapes removed is always the input.
    - **The console starts as quietly as `rails c`.** The host boots with
      `app.Boot(ctx, nil, app.WithLogger(log))`: no configuration summary (the
      server still prints it), and a logger that drops INFO and keeps
      warnings and errors on stderr. `Boot` gained a variadic `BootOption`
      (`WithLogger`) rather than a new signature, so the server and the runner
      call it as before. The host reads the one INFO record it needs ("schema
      applied", with its `from` and `to`) to print `applied 2 migrations (now
      at 2026…)`; nothing is printed when the schema was current. The opening
      is `Loading development environment (Bogie v1.2.3, blog)` and `Type
      "help" for help.`; the Bogie version is passed to the host as a flag, so
      a new tool version does not rebuild it. These lines are for a person:
      with stdin piped they are not printed (stdout holds only results); with
      stdin at a terminal and stdout captured they go to stderr.
    - **The prompt is `blog(dev):001> `**, `blog(dev):002* ` while a
      statement is unfinished (`development` is `dev`, `production` `prod`,
      others as they are). The number counts the lines typed, as irb does, so
      a three-line function shows 001, 002, 003 and the next input 004;
      blank lines and comments do not count. Piped sessions print no prompt;
      `--echo` keeps its `> ` / `. ` transcript format, which `bin/ci` and the
      goldens rely on. `help`, `exit` and `quit` (also `exit()`, `quit()`)
      are answered by the loop, at the start of a statement, so they work
      whatever yaegi can do; `exit` ends with status 0 (1 only if an earlier
      piped line failed) and Ctrl-D still works. The help text
      (`templates/console/help.go`) names a Get and a List method found on the
      store by reflection, so its examples exist in the app, and carries the
      yaegi limits that used to be in the banner; each example was run in a
      session.
    - **Scripts live in `script/`, not the app root.** `bogie runner` takes
      any file, but a package-less `script.go` saved in the root breaks `go
      build .`, `go list ./...` and `go vet ./...`, and the first docs said to
      do exactly that. Candidates were a folder Go skips by name (`_script/`,
      the `testdata` rule) and a folder whose files carry `//go:build ignore`.
      Chosen: **`script/` with `//go:build ignore` and a `package main`
      line.** `script/` is the name Rails apps had for this, and `//go:build
      ignore` is the idiom Go itself uses for `go run` helpers, so every
      tool already agrees: `go build ./...`, `go vet ./...`, `go list ./...`,
      `go test ./...` and golangci-lint skip it without configuration
      (checked on a generated app with a script present), where a `_` folder
      is hidden from `./...` but `gofmt` still walks it, and a
      constraint says in the file itself that it is not part of the build. The `package main` line is required for a different reason: the
      app's lint step is `gofmt -l .`, and gofmt rejects a package-less
      file in either kind of folder, so a statements-only script cannot live
      in the repo. `bogie g script NAME` therefore writes the declarations
      shape (`func run() error`) with that header; the runner blanks the
      `//go:build` line (line numbers hold, so `script/x.go:6` in a compile
      error is still the user's line 6) and still accepts any file anywhere,
      `/tmp/x.go` with no package clause included. The generator is small
      because a seed's is the same shape minus the marker: no wiring, so
      `bogie d script NAME` removes the file, `--pretend` and `skip`/
      `conflict` behave as for any generator, and `doctor` has nothing to
      check. The app ships `script/README.md` (so the folder exists in git)
      and `.dockerignore` keeps it out of the image. Known cost: an editor
      sees `ctx`, `s` and `fmt` as undefined in a script, since they come from
      the runner's wrapper.
    - **Symbols are cached.** `yaegi extract` writes the tables the
      interpreter needs for `app/models`, `db/adapter`, `db/sqlc` and the
      pgx types they use (about 2 s per package). They are regenerated when
      a hash of the app's `go.mod` and `go.sum`, the host's `go.mod` (the pins),
      the Go version, the package list and the
      sources of those three directories changes, which includes `bogie g
      model`; otherwise only the host is rebuilt (0.6 s warm).
    - **An `Evaluator` interface** (`Eval`, `Incomplete`) sits between the
      loop (`templates/console/repl.go`, tested against a fake) and yaegi, so
      yaegi v2 or ixgo can replace v0.16.3 later without touching the loop.
      v2.0.1 (tagged 2026-11-27) has generics but a session can only import
      the standard library, so there is no way yet to load `s` into it.
    - **What yaegi v0.16.3 cannot do**, and `help` and the error hints say so: inferred
      generic calls (explicit instantiation works), most of `slices` and
      `maps`, `min`/`max`, range-over-func, and `yaegi extract` silently drops
      generic functions such as `pgx.CollectRows`. A generic call over an app
      type can panic the interpreter; the host recovers and says to use the
      runner. It is a Go 1.21-era interpreter, so the gap grows with Go.
    - **Scripting.** Piped lines are evaluated in order and their values
      printed (`--echo` makes a transcript); the exit status is 1 when any
      line failed. `bin/ci` uses it.
    - **The SQL that runs is printed, as in a Rails console** (2026-12-11).
      The boundary stays: `db/adapter` has `Open(ctx, url, opts ...OpenOption)`
      and `adapter.WithQueryLog(fn)`, a plain callback `(sql, args, duration,
      err)` that attaches a pgx `QueryTracer` only when given (without it,
      the old `pgxpool.New` path, no overhead, so the server and `bogie
      runner` are unchanged); `app.WithQueryLog` forwards it from `Boot`.
      `WithQueryObserver` is the same tracer with the statement's context
      (`ctx, sql, args, duration, err`), for a recipe or other observer that
      has to know which request ran the query. The
      host, which may import pgx, puts its own tracer on the pool behind `q`
      and `db`. Both feed `SQLLog` (`templates/console/sqllog.go`, stdlib
      only, copied into the host like `repl.go`): one line per statement on
      stderr, `  ListPosts (1.2ms)  SELECT ... LIMIT $1  [20]`, whitespace
      collapsed, sqlc's `-- name:` comment as the label, long strings and blobs
      cut to 40 characters, a failed statement followed by `  ERROR: ...`,
      dimmed when the session has color. Start-up is never logged (the switch
      is turned on after boot). It is on at a terminal and off when piped;
      `--sql` and `--no-sql` override (both is an error) and `sql`, `sql on`,
      `sql off` at the prompt toggle it, answered by the loop like `help`. In
      production (`config.EnvProduction`) the arguments print as `[redacted]`.
      A v1.1.0 app has no `app.WithQueryLog` and the host is compiled against
      its `boot.go`, so `bogie console` looks for `func WithQueryLog(` there:
      absent, the host omits it, says once at an interactive start that
      `s` is not logged until `bogie app:update`, and still logs `q` and `db`.
      `app:update` brings `app/boot.go` and `db/adapter/store.go` in by the
      ordinary 3-way merge (tested against the v1.1.0 files).

### 12.15 WebSocket channels: opt-in, coder/websocket, LISTEN/NOTIFY (2026-12-12, issue #58)

Stage 1 of #58. A channel is a WebSocket endpoint in the app's own `serve`
process, generated and wired like a controller, and nothing exists until the
first one is asked for.

- **Opt-in, not a `new` flag.** `bogie new` is unchanged: no
  `app/channels`, no direct `coder/websocket` requirement (a tool's
  dependency lists it as indirect in every app, which links nothing). The first
  `bogie g channel NAME` writes the shared package, runs
  `go get github.com/coder/websocket@v1.8.16` (then `go mod tidy`, so the
  requirement is direct), and wires the hub; each later channel is its own two
  files and three lines. `bogie d channel NAME` takes those back and leaves
  `app/channels` for the next one, as `app/jobs` stays after the last job.
  A `--channels` flag on `new` was not added: a template variable for a
  package most apps never use, and a merge like `--jobs`'s to enable it later,
  for what plain marker lines do.
- **The library.** `github.com/coder/websocket` (formerly nhooyr.io/websocket):
  context-first, maintained, no dependencies of its own, origin checks built
  in. gorilla/websocket was the alternative; its API predates contexts.
- **The layout.** `app/channels/`: `channels.go` (`Start`, `Topic`,
  `Room`), `hub.go`, `broadcaster.go` (the interface, `MaxPayload`, the
  in-memory `MemoryBroadcaster`), `postgres.go`, their tests, and one
  `<name>_channel.go` per channel. A channel is a plain `http.Handler`;
  `routes.go` mounts it with `gin.WrapH`, so Gin still stops at
  `app/controllers` (rule 5). Topics are `<channel>:<room>`, the room from
  `?room=` (default `lobby`), at `/ws/<name>`.
- **Wiring.** Above the existing markers, no new ones: a `Channels *channels.Hub`
  field and one per channel on the root `Server`, the hub's start (a
  statement and its error check, inserted as one multi-line wire whose first
  line makes it idempotent) and each channel's construction above
  `bogie:wire`, a `r.GET` above `bogie:routes`. `_ = a.Server.Channels.Close()`
  goes below `Application.Close`'s first line, which is checked with the
  markers before anything is written, so a missing anchor is a named error
  with no partial write. The hub still closes first; `// bogie:close` sits
  under that line, before the store. Marker inserts now compare
  word by word, since gofmt pads a field once a longer one joins it.
- **Across servers, without Redis.** `PostgresBroadcaster` LISTENs on one
  dedicated `pgx.Conn` per process (application_name `bogie-channels`),
  opened from the database URL, never a slot of the store's pool, and
  publishes with `pg_notify` on a two-connection pool of its own. Every topic
  shares one Postgres channel, `bogie_channels`; the topic travels in a JSON
  envelope with the payload (text as is, anything not UTF-8 base64). A dropped
  LISTEN connection is reopened with backoff (100 ms doubling to 5 s) and
  LISTENs again; NOTIFY is not stored, so what is published mid-reconnect is
  lost to that server, which the generated comments say. Postgres refuses a
  NOTIFY payload of 8000 bytes; `MaxPayload` is 7,500 bytes of envelope, and
  `Publish` returns `ErrPayloadTooLarge` above it without a round trip. The hub
  sets the WebSocket read limit to the same number. Swapping to Redis or NATS
  is one file with the three-method interface and one line in `Start`.
- **The hub.** Subscribes each connection before it counts it, writes from one
  goroutine per connection with a 10 s write timeout, and disconnects a client
  more than 32 messages behind (StatusPolicyViolation, "too slow") rather than
  holding up the others. It lifts the server's read and write deadlines before
  the upgrade (`http.ResponseController`), which would otherwise cut a
  connection after 30 s. `Close` sends StatusGoingAway to every connection,
  waits up to 10 s, then closes the broadcaster; Serve answers 503 from then
  on. Same-origin by default, `WithOrigins` for others, any origin in
  development only (`AllowAnyOrigin(cfg.Env == config.EnvDevelopment)`).
- **Tested** in the generated app's own suite (Ginkgo, `app/channels`): the
  hub's fan-out, cleanup, size limit, close, origins and deadlines over a
  `MemoryBroadcaster`; and, labelled `postgres`, two
  `PostgresBroadcaster`s with a hub and an HTTP server each on the test
  database, a client on each, plus a reconnect after
  `pg_terminate_backend`. bin/ci runs those, and also builds the app once,
  serves it twice on two ports, and has a client on each prove a message
  crosses between the two processes.
- **Stage 2, not here:** an Action Cable / Turbo Streams adapter at `/cable`
  (welcome, ping, subscribe and message frames, `signed_stream_name`
  verification, Rails' `action_cable` NOTIFY channel), as its own PR.

---

## 13. Milestones

- **M0 — decide.** ~~Name~~ (Bogie, §11); ~~claim the GitHub org~~; register
  the domain; ~~answers to §12.1–12.3~~ and ~~§12.10~~ (decided 2026-09-30);
  read geng and Autostrada; draft the launch essay (done, in review).
- **M1 — skeleton.** Repo, `bogie new` producing an app that builds, migrates,
  seeds, reads its credentials and serves; `bin/ci` green. **Done 2026-10-02.**
- **M2 — generators.** `g migration`, `g model`, `g controller`,
  `g service`, `g job`, `d`, markers, `doctor`, golden tests, marker-removal
  tests, River behind `--jobs`. **Done 2026-10-02.**
- **M3 — agent layer.** `AGENTS.md`, recipes, a lint rule
  or test that catches an unregistered controller.
- **M4 — dogfood.** Regenerate the kchat skeleton with the tool and diff (§9,
  "Done 2026-10-03"). It found the deploy half missing; fixed the same day.
- **M5 — publish.** README, first tagged release, `go install` as the one
  install (no Homebrew tap, decided 2026-10-03: a tool for people about to
  write Go can ask for Go). Before the tag: version from the build, recorded
  as-is in `bogie.toml` (§5a). Done except the tag and the essay.
- **M6 — app:update.** `bogie app:update` as a three-way merge (§5a); the
  first feature after the first release, because it needs two versions to exist.
