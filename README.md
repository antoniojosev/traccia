# Traccia

[![CI](https://img.shields.io/github/actions/workflow/status/antoniojosev/traccia/ci.yml?branch=main&label=CI)](https://github.com/antoniojosev/traccia/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/antoniojosev/traccia?sort=semver)](https://github.com/antoniojosev/traccia/releases/latest)
[![Go version](https://img.shields.io/github/go-mod/go-version/antoniojosev/traccia)](go.mod)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Self-hosted, privacy-first web analytics. One Go binary, one Postgres
database, no external dependencies to track pageviews, custom events and
errors across as many projects as you want.

Built to be extended: swap storage, GeoIP resolution or user-agent parsing
by implementing a small Go interface, or drop a `.js` file into a folder
to react to events and add dashboard panels — no forking required.

![Traccia dashboard — visits over time, top pages, referrers, devices, custom events, errors and a plugin-declared panel](docs/screenshots/dashboard.png)

## Why

Most self-hosted analytics tools are either a full product you can't extend
without forking (Umami, GoatCounter) or a library you have to wire into your
own backend (no dashboard, no story for non-Go projects). Traccia aims to be
both: a deployable product with sane defaults, and a set of ports you can
swap without touching a usecase.

Two ways to extend it, depending on how deep you need to go:

- **Go ports** — `EventRepository`, `GeoResolver`, `UserAgentParser`, …
  are interfaces; implement one, wire it in `cmd/api`, rebuild. See
  [Architecture](#architecture).
- **JS plugins** — a `.js` file in `PLUGINS_DIR`, run by an embedded
  [goja](https://github.com/dop251/goja) runtime (no Node, no extra
  process). Mutate or drop events before they're stored, fire webhooks,
  declare dashboard panels. No recompiling. See [Plugins](#plugins).

## Quickstart

```bash
cp .env.example .env   # set ADMIN_TOKEN to a long random string
docker compose up -d
```

Don't want to build? Every tagged release ships prebuilt binaries
(linux/darwin, amd64/arm64) on the [Releases](https://github.com/antoniojosev/traccia/releases)
page and a multi-arch image at `ghcr.io/antoniojosev/traccia`. The bare
binary only needs `DATABASE_URL` pointing at a Postgres database; it creates
and updates its own tables at boot.

Create a project at `http://localhost:8080/admin` — the first visit walks
you through creating your own admin account (username + password, not
`ADMIN_TOKEN` — see [Admin panel](#admin-panel) below). Or script it:

```bash
curl -X POST http://localhost:8080/api/v1/projects \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"name": "My Site", "domain": "example.com"}'
```

Either way you get back an API key you'll only see once — it's only
needed to *read* stats, never to send events.

Embed the tracking script on your site, using the `project_id` from the
response above (this ID is public by design — see [Security model](#security-model)):

```html
<script src="http://localhost:8080/t.js" data-project="<project_id>" defer></script>
```

Pageviews are tracked automatically — one per distinct path, so SPA
routers that call `history.replaceState` on every navigation don't
double-count. Give the project its domain when you create it: events sent
from anywhere else (localhost, preview deploys) are then refused. Several
domains go separated by commas; subdomains are included.

To leave your own visits out, open your site once with `?traccia=off` in
each browser you use (`?traccia=on` undoes it).

To know which post or video brought people, tag the links you share:
`https://example.com/?utm_source=instagram&utm_campaign=launch`. They show up
under campaigns; `?ref=name` works as a shorthand for the source.

Add `data-errors="true"` to the tag to also report uncaught
exceptions and unhandled promise rejections as `error` events (message,
stack, source, line; capped at 10 per page load). Vendoring `t.js` into
your own `/public`? Point `data-host` at your Traccia origin. For custom
events:

```js
traccia.track("calculator_used", { from_currency: "USD", to_currency: "VES" });
traccia.identify({ plan: "pro" }); // durable traits, not repeated per event
```

Or declaratively, without writing JS:

```html
<button data-traccia-event="signup_clicked">Sign up</button>
```

Read stats (requires the secret API key from project creation). By default,
bot traffic (detected via user-agent) is excluded; anyone you've
`identify()`'d with a `name` is included unless you opt out:

```bash
curl "http://localhost:8080/api/v1/stats?since=2026-07-01T00:00:00Z" \
  -H "Authorization: Bearer <api_key>"
```

Both filters are query parameters — to include bots and exclude anyone
you've named (e.g. yourself):

```bash
curl "http://localhost:8080/api/v1/stats?include_bots=true&exclude_named=true" \
  -H "Authorization: Bearer <api_key>"
```

Or skip curl entirely: visit `http://localhost:8080/dashboard` and log in
with the API key — see [Dashboard](#dashboard) below.

## Dashboard

Server-rendered (HTMX + Go templates, no frontend build step) and embedded
in the binary via `embed.FS` — same "one binary" story as the tracking
script. Log in with a project's API key at `/dashboard` to see:

- Visitors, pageviews, sessions and bounce rate against the previous period,
  and pageviews per day — or per hour, for today (uPlot, vendored, no CDN)
- Top pages, traffic sources, campaigns, countries, device types, browsers
  and operating systems. Sources and campaigns count visitors, not pages
- Custom events and errors, grouped by name, with a drill-down into the
  last 50 occurrences of any one of them (including full metadata)
- Toggles for the same `exclude_named`/`include_bots` filters the API
  supports

Days start at midnight in `TIMEZONE` (an IANA name such as
`America/Caracas`; UTC by default).

### What counts as a bot

Crawlers, headless browsers and HTTP libraries by user agent; browsers that
admit being automated (`navigator.webdriver`); and Google's crawl range,
because Googlebot also renders pages as plain Chrome. Add networks of your
own — say, the ones your host takes deployment screenshots from — with
`BOT_NETWORKS=203.0.113.0/24,2001:db8::/32`. Bots are stored and hidden, not
discarded.

Sessions are signed cookies (`SESSION_SECRET`, falls back to one derived
from `ADMIN_TOKEN` if unset — set your own for production) — there's no
server-side session store, so nothing to clean up and nothing lost on
restart except active logins.

Want to see it with data instead of an empty state? `EVENTS=300 ADMIN_TOKEN=... ./scripts/seed-demo.sh`
creates a demo project and floods it with a realistic mix of traffic.

Login attempts are rate-limited per IP (`LOGIN_RATE_LIMIT_PER_MINUTE`,
default 10/min) — much stricter than the ingest limit, since this is the
only thing standing between an API key and someone brute-forcing it.

## Admin panel

`/admin` — a human account (username + password), a different and more
privileged trust level than a project's own dashboard login (which only
proves you know *one* project's API key). The **first visit** to `/admin`
walks you through a one-time setup to create that account; after that it's
a normal login, and there's no open registration — the setup form itself
redirects to login once an account exists, so it can't be used to add a
second one.

- **Compare every site at once** — the first screen: visitors against the
  previous period, pageviews, errors, bots and last visit
- **List** every project (name, domain, ID, created date)
- **Create** a new one, with the same one-time API key reveal as the API
- **Delete** one, with a confirmation step — irreversibly deletes its
  events and visitors too (`ON DELETE CASCADE`)
- **Jump straight into a project's dashboard** with one click, without
  needing that project's API key — the admin panel mints the dashboard
  session directly, since an admin account already implies more trust
  than any single project's key
- **Add more admin accounts** at `/admin/users`, for a teammate — this is
  the one place open registration *is* allowed, since it's gated by
  already having a valid admin session, not by the account being the
  first one

This account is unrelated to `ADMIN_TOKEN`, which stays exactly what it
was: the API's machine credential for scripting `POST /api/v1/projects`
(used by `scripts/seed-demo.sh`, CI, whatever you automate). Pasting a
64-character hex token into a browser login form never made much sense as
a *human* login — now it doesn't have to.

## Ask an AI assistant (MCP)

Set `MCP_TOKEN` to a long random string and Traccia answers the
[Model Context Protocol](https://modelcontextprotocol.io) at `/mcp`, with
three read-only tools: `list_sites`, `site_stats` and `recent_events`. For
Claude Code:

```bash
claude mcp add --transport http traccia https://your-traccia.com/mcp \
  --header "Authorization: Bearer $MCP_TOKEN"
```

The token reads every project, so treat it like the admin password. Without
it the endpoint doesn't exist.

## Weekly summary and error alerts

With a channel configured, Traccia sends a summary of every site on Mondays
at 8:00 and, at most once an hour, the errors a site hadn't had in the past
week. Either set `TELEGRAM_BOT_TOKEN` and `TELEGRAM_CHAT_ID`, or
`NOTIFY_WEBHOOK_URL` for anything that accepts `{"text": "..."}` (Slack).

## Plugins

Drop a `.js` file in `PLUGINS_DIR` (default `./plugins`) and restart — no
recompiling, no separate process, no Docker image changes. Each plugin
runs in its own embedded [goja](https://github.com/dop251/goja) runtime
(pure-Go JS, no Node) with a curated sandbox: `log`, `http.post`
(fire-and-forget webhooks), and `kv.get`/`kv.set` (small persistent state,
namespaced per plugin). No filesystem, no `require`, no arbitrary network.

Two extension points:

```js
// Runs before every event is saved. Mutate it, or return null to drop it.
function onEvent(event) {
  if (event.type === "error") {
    http.post("https://hooks.slack.com/services/...", { text: "Error: " + event.name });
  }
  return event;
}

// Runs once at load — declares a panel the dashboard renders server-side.
// A plugin never ships its own frontend JS; this is why the dashboard is
// server-rendered HTMX instead of a SPA.
function registerPanel() {
  return { title: "Calculator usage", eventName: "calculator_used", chart: "line", groupBy: "from_currency" };
}
```

A panel's `groupBy` is real: the dashboard groups that event name's
occurrences by that metadata key's value (JSONB `metadata->>'key'`) and
renders the counts — e.g. how many `calculator_used` events had
`from_currency: "USD"` vs `"VES"`. Events missing that key are excluded,
not lumped into an empty bucket.

Full API reference, limitations (a ~100ms time budget per `onEvent` call,
sequential execution per plugin, why a plugin error keeps the event
instead of dropping it) and working examples: [`docs/plugins.md`](docs/plugins.md).

## Privacy

- One first-party cookie holding a random ID, for 13 months. No
  fingerprinting, nothing shared across sites.
- Browsers sending Global Privacy Control or Do Not Track get no cookie.
  Neither does anyone if you add `data-cookieless="true"` to the tag. Those
  visits are told apart by a keyed hash that changes every day and can't be
  linked across days or projects.
- IP addresses lose their last octet (80 bits for IPv6) before being stored.
- Referrers lose their query string.
- `RETENTION_DAYS=365` deletes older events daily. Off by default.

Whether you need a consent banner depends on your visitors' jurisdiction.

## Security model

Three trust levels, each gating something different:

- **`project_id`** (returned on project creation, embedded in the public
  `<script>` tag): identifies which project an event belongs to. It's not a
  secret — anyone who can read your page source can already send it fake
  events, the same tradeoff Google Analytics, Plausible and Umami all make.
  A per-IP rate limit on `/api/v1/track` and `/api/v1/identify` (in-memory,
  single-node — see `RATE_LIMIT_PER_MINUTE`, default 120/min) and a 64 KB
  body limit are the real defense here, not secrecy. Matching the `Origin`
  header against the project's domain keeps accidental traffic out; outside
  a browser it can be forged.
- **`api_key`** (shown once on project creation): gates *reading* that one
  project's aggregated stats. It never appears in client-side code.
- **Admin account** (username + password, see [Admin panel](#admin-panel)):
  gates creating/listing/deleting *every* project and viewing any of their
  dashboards — the most privileged tier. Separate from `ADMIN_TOKEN`,
  which is the API's own machine credential and never touches the panel.
  The dashboard's project switcher (top bar, next to "Cerrar sesión")
  only appears — and only works — when the request also carries a valid
  admin session; a plain per-project dashboard session (just an `api_key`)
  can never see or reach another project's data through it.

`/dashboard/login`, `/admin/login` and `/admin/setup` are all rate-limited
per IP (`LOGIN_RATE_LIMIT_PER_MINUTE`, default 10/min) — the actual
defense against brute-forcing a password or API key, since none of these
secrets are otherwise throttled.

`GET /healthz` checks Postgres connectivity (`pool.Ping`), not just "the
process is up" — `pgxpool` connects lazily, so without this check the
server could report healthy before Postgres actually finished booting.

## Backups

Everything lives in one Postgres database (`traccia_pgdata`, the volume in
`docker-compose.yml`), so backing up is just `pg_dump` against the
`postgres` service:

```sh
make backup                                 # writes ./backups/traccia-<UTC timestamp>.dump
make restore FILE=./backups/traccia-....dump # destructive — drops and recreates every object first
```

Both wrap `docker compose exec`, so run them from a shell where the stack
is up (`docker compose up -d`). `pg_dump`'s custom format (`-Fc`) is used,
which is compressed and safe to restore into a different Postgres version
than the one that produced it. There's no automated schedule — cron your
own call to `make backup` (or `scripts/backup.sh` directly) if you want one.


## Deploying to production

`docker-compose.prod.yml` is the same stack hardened for a public host:
Postgres stays on the internal network instead of binding `5432` on the
host, the app publishes no port (a reverse proxy routes to it by domain),
the database password comes from the environment, and both containers get
memory limits and healthchecks.

Required environment variables — the stack refuses to start without them:

```bash
ADMIN_TOKEN=        # machine credential for POST /api/v1/projects
SESSION_SECRET=     # signs dashboard/admin login cookies
POSTGRES_PASSWORD=  # database password (embedded into DATABASE_URL)
```

On [Dokploy](https://dokploy.com): create a **Compose** service pointing
at this repo with `docker-compose.prod.yml` as the compose path, set the
three variables in the Environment tab, then add a domain routing to the
`traccia` service on port `8080` (the compose file already joins the
external `dokploy-network` so Traefik can reach it). Pending migrations are
applied at every boot, including on databases created before Traccia did
this itself — back up before upgrading.

On a plain VPS without Dokploy: remove the `dokploy-network` block and put
your own reverse proxy (Caddy, nginx) in front of the `traccia` service.

## Architecture

Hexagonal: `internal/domain` and `internal/usecase` have no knowledge of
Postgres or HTTP. Everything they depend on is an interface in
`internal/ports`, with a default implementation under `internal/adapters/*`:

| Port | Default adapter | Swap it for |
|---|---|---|
| `EventRepository` | Postgres | ClickHouse, SQLite |
| `UserAgentParser` | small heuristic parser | a full regex-database parser |
| `GeoResolver` | no-op, or MaxMind if `GEOIP_DB_PATH` is set | IP2Location, a paid geo API |
| `BotDetector` | Google's crawl range plus `BOT_NETWORKS` | a commercial IP list |
| `Notifier` | Telegram or a webhook | email |
| `APIKeyHasher` | SHA-256 | — |
| `PasswordHasher` | bcrypt | — |

`GeoResolver`'s MaxMind adapter reads a local GeoLite2/GeoIP2 City
`.mmdb` file — no network calls. The database itself isn't bundled (needs
a free MaxMind account and its license doesn't permit redistribution):
download your own and point `GEOIP_DB_PATH` at it. Unset or a bad path
falls back to the no-op resolver with a warning, never a boot failure.
[DB-IP Lite](https://db-ip.com/db/lite.php) works too and needs no account
(CC BY 4.0 — the dashboard shows the required credit).

```
cmd/api          entrypoint, wiring
internal/
  domain         Event, Visitor, Project, AdminUser, Stats — no external deps
  ports          interfaces the domain depends on
  usecase        TrackEvent, IdentifyVisitor, GetStats, CreateProject, ...
  adapters/
    postgres     default storage
    httpapi      HTTP transport, no business logic
    useragent    default UA parser
    geoip        default (no-op) geo resolver
    apikey       default API key hasher (SHA-256 — high-entropy tokens)
    password     default password hasher (bcrypt — low-entropy human passwords)
    ratelimit    shared per-IP token bucket (ingest limit + stricter login limit)
    webui        design system shared by dashboard + admin, served at /assets/
    dashboard    embedded HTMX dashboard (templates, static, sessions)
    admin        embedded HTMX admin panel — accounts, projects, jump to dashboard
    mcp          read-only statistics for AI assistants
    notify       Telegram and webhook messages
    botnet       bots recognized by network
    session      shared HMAC-signed cookie sessions (dashboard + admin)
    plugins      goja plugin runtime + EventRepository decorator
sdk/js           tracking script — plain <script> tag or npm package,
                 same file, embedded into the Go binary and served at /t.js
migrations       plain SQL, embedded and applied at boot
docs/plugins.md  plugin API reference and limitations
plugins-examples reference plugin scripts (not loaded automatically —
                 copy into PLUGINS_DIR to try one)
```

## Roadmap

- A way to recover admin access if you lose the password — right now that
  means deleting the row from `admin_users` directly and redoing setup.
  No email/SMTP exists in this project, so a proper "forgot password"
  flow is a bigger addition than it sounds; documented here rather than
  half-built.
- npm publish for `sdk/js` — the package is ready under `sdk/js/`, just
  never pushed to the registry yet.
- A ClickHouse or SQLite `EventRepository` adapter — the port is already
  adapter-agnostic (see [Architecture](#architecture)), Postgres is just
  the only one implemented so far.
- Real chart rendering for plugin panels — `chart: "line" | "bars"` is
  accepted in the spec but every panel renders as a name/count table today.

## License

MIT
