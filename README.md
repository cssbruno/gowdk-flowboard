# FlowBoard

A Linear-style Kanban + chat app built on **GOWDK v0.5**, shipped as a single Go
binary. FlowBoard's thesis: **one Go domain command powers every surface** — web
form, command palette, automation, and MCP tool — with no duplicated business
logic.

> Status: **Phase 1 vertical slice.** Proves the command/event/query keystone
> end-to-end. Not production-ready.

## What the slice proves

The domain lives in one package, [`src/issues`](src/issues/contracts.go), wired
into GOWDK's `runtime/contracts` registry:

| Concern | Contract |
| --- | --- |
| Create a card | `CreateIssue` command |
| Move a card | `MoveIssue` command |
| Read the board (JSON / MCP read surface) | `GetBoard` query |
| Backend facts | `IssueCreated`, `IssueMoved` domain events |
| Audit trail | event subscribers |
| Live board refresh | `RegisterInvalidation[event, GetBoard]` |

Every contract is registered once and runs under a **role** (`web`, `worker`,
`api`, …). The generated web adapters call them as `RoleWeb`; a future MCP
server / worker calls the *same* handlers via `ExecuteCommandForRole` — that is
the whole architecture.

FlowBoard is also a **framework test** for GOWDK v0.5, dogfooding the runtime
with **no handwritten JavaScript and no HTML generated in Go**.

Verified at runtime (`gowdk build` → run binary → curl):

- **`g:command` adapters** bind the same `CreateIssue`/`MoveIssue` commands
  (`{"id":"FB-1"}`, `{"ok":true}`) — the native contract write path.
- **`g:query=issues.GetBoard`** returns full board JSON (the MCP/client read
  surface) at `/board` with `Accept: application/json`.
- command → domain event → subscriber → audit trail (`activity` in the query).
- One registry (`issues.localRegistry`) is shared by the web adapters and the
  non-web callers a future MCP server / worker will use, so one command powers
  every surface.

### Open framework finding: rendering a live server-data list

The contract/JSON layer is solid, but **v0.5 has no declarative way to render a
request-time, server-driven list** (the visible Kanban board) without either
generating HTML in Go or using a client island:

- `g:html` rejects `load{}` data (tainted / XSS-safe by default).
- `g:for` passes `gowdk check` in a page view but **fails `gowdk build`**:
  *"g:for collection is invalid: unknown client value"* — `g:for` binds client
  (island) state only, not SSR `load` data.
- Island `state` seeds at **build time**, is browser-visible, and per the docs
  must not carry server/db state — so islands can't hold the live board either.

So the board's read model is currently exposed as JSON via `g:query`; the
in-document visual render is the open design question (see project notes).

## MCP server (the headline feature)

`cmd/mcp` is a stdio JSON-RPC MCP server with **no business logic of its own** —
every tool routes through the same `issues.*` contracts the web UI uses, under
`RoleAPI`. Tools: `get_board`, `create_issue`, `move_issue`. Verified: an MCP
session created `FB-1`/`FB-2` and moved `FB-1` to In Progress through the exact
commands a web form would call. That is the whole thesis — one command layer,
every surface.

> Note: the web server and MCP server are separate processes and today each hold
> their own in-memory store. Production shares state via SQLite/Postgres so web,
> MCP, and workers see one board.

## Auth + styling

- **Auth** (`addons/auth`): PBKDF2 + signed-cookie sessions. `/` is a public
  login page; `/board` is `guard auth.required, role:user`. The guard registry
  and auth provider are wired through generated-app hooks
  (`apphooks/flowboard_hooks.go.txt`, copied into `gowdkapp` by the build
  script). Demo creds: `demo@example.com` / `demo-password`.
- **Tailwind** (`addons/tailwind`): Tailwind v4 via the standalone CLI (no npm).
  `tailwind.css` declares `@source "./src/**/*.gwdk"` so utilities used in
  views are generated. Install the CLI: download `tailwindcss-linux-x64` to
  `~/.local/bin/tailwindcss`.

## Run

```sh
export PATH="$HOME/.local/bin:$PATH"        # gowdk v0.5.0 + tailwindcss
export GOWDK_AUTH_SESSION_SECRET="dev-auth-session-secret-32-bytes-min!!"
export GOWDK_CSRF_SECRET="dev-csrf-secret-32-bytes-minimum-ok!!!"

# Web (build.sh injects the auth hooks into the generated app, then builds)
./scripts/build.sh
GOWDK_ADDR=127.0.0.1:8099 ./bin/site        # http://127.0.0.1:8099  (login → /board)

# MCP (stdio)
go build -o bin/flowboard-mcp ./cmd/mcp
./bin/flowboard-mcp                          # speak JSON-RPC (MCP) on stdin/stdout
```

## Layout

```
gowdk.config.go              # addons: ssr, contracts, realtime, auth, tailwind
tailwind.css                 # @import "tailwindcss" + @source for .gwdk views
src/issues/contracts.go      # domain: commands, query, events, store, registry (web + api roles)
src/pages/login.page.gwdk    # public login page (Tailwind)
src/pages/board.page.gwdk    # protected board: g:command forms + g:query region (Tailwind)
src/pages/board.go           # LoadBoard SSR data (data only, no HTML)
src/pages/auth.go            # sessions, login/logout, guard, auth provider
cmd/mcp/main.go              # MCP stdio server over the same contracts (RoleAPI)
apphooks/flowboard_hooks.go.txt  # GOWDKGuardRegistry + GOWDKAuthProvider (injected into gowdkapp)
scripts/build.sh             # copies hooks into generated app, then `gowdk build`
```

## Key GOWDK v0.5 constraints that shape FlowBoard

1. **Form field names must match Go struct fields exactly** (case-sensitive).
   `CreateIssue{Title, Status}` → `name="Title"`, `name="Status"`. The framework
   injects/strips `_gowdk_csrf` itself.
2. **CSRF is on by default** — `GOWDK_CSRF_SECRET` is required; `g:command` forms
   get a hidden token automatically.
3. **Request-time dynamic lists can't use `g:html` or `g:for` in a page view.**
   `load{}` fields are treated as tainted (XSS-safe default), so `g:html` rejects
   them; `g:for`/`g:if` are stateful-component (island) only. Dynamic server HTML
   in a document goes through the **fragment-swap** path (`g:post` + `g:target`,
   Go owns escaping) or a client island. This decides how the board, chat, and
   activity views render — see the open decision in project notes.
4. **Event subscribers are role-filtered.** A `RoleWorker` subscriber does not run
   during `RoleWeb` command dispatch. Single-binary in-process audit uses no
   explicit role; production uses `RoleWorker` + outbox (`runtime/contracts/fileoutbox`)
   + an event worker.

## Roadmap

Phase 1 core tracker (this slice) → 2 chat/threads → 3 SSE realtime → 4 files →
5 MCP server → 6 palette/search/inbox → 7 Postgres + prod hardening.
