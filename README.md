# utils-go — minimal utilities for a normal Go web app

This intentionally **does not try to build a web framework**. It contains nine focused packages for a small Go web app. Only the authentication and rate-limiting packages add dependencies (`golang.org/x/crypto` and `golang.org/x/time`).

**Requirements:** Go 1.27.5+ (latest security-patched Go 1.27 at creation, December 2026). `encoding/json/v2` is stable in Go 1.27.

## Packages

| Package | Responsibility | Why it is useful |
| --- | --- | --- |
| `httpx` | Bounded, strict request JSON and form decoding; JSON responses; RFC 9457 problem details; server with timeouts and clean shutdown | HTTP error and request conventions that `net/http` does not choose for you |
| `config` | Load a flat typed struct from environment variables, with defaults, required fields and a validation hook | Startup mistakes should fail fast |
| `pagination` | Validate `limit` and `offset` with maximum limits | Avoid subtle mistakes in list endpoints |
| `views` | `html/template` pages with layouts, partials and `<Card>` components, buffered rendering, fragments, and static files with content-hashed URLs | `html/template` leaves loading, layout and caching conventions to you |
| `headers` | Consistent browser security headers, opt-in CSP and HSTS | Simple security defaults without pretending to solve authentication |
| `retry` | Context-aware retries with capped exponential backoff and optional full jitter | Handle transient failures in safe-to-repeat operations |
| `jobs` | Bounded worker pool with optional periodic tasks | Limit concurrent work and detect a full queue |
| `password` | Argon2id PHC hashing, verification, rehash detection | Password storage using per-password random salts |
| `session` | Opaque server-stored sessions with secure cookies, revoke and rotate | Simple HTTPS login/logout on one server instance |
| `ratelimit` | Bounded per-client token buckets and HTTP 429 middleware | Throttle login/registration and sensitive endpoints |

## Setup

1. The module path is `github.com/esrid/utils-go`. If you fork it, replace it in `go.mod` and update the imports in `example/main.go`.
2. Run `go mod tidy` once to download/checksum the two external dependencies and generate `go.sum`.
3. Run `go test -race ./...` with Go 1.27.5+.
4. Run `go run ./example`.
5. Try:
   - `curl http://localhost:8080/healthz`
   - `curl 'http://localhost:8080/messages?limit=10&offset=20'`
   - `curl -i -X POST -H 'Content-Type: application/json' --data '{"text":"hello"}' http://localhost:8080/echo`

Or move the packages into your app's `internal/` directory, which I'd recommend until you need them in multiple Go projects.

## Important constraints

- **JSON v2:** Uses `encoding/json/v2`'s stable Go 1.27 API, including `RejectUnknownMembers`. JSON request bodies default to 1 MiB maximum. Decoder rejects unknown fields, duplicate JSON keys and multiple top-level JSON values, and a top-level `null`. Change the limit per handler.
- **Request errors:** `httpx.RequestError.Message` is safe to display. `Cause` is for logging; do **not** expose internal parsing or database errors to clients.
- **Form bodies** – `form, err := httpx.ReadForm(w, r, 0)` reads up to 1 MiB of URL-encoded fields and excludes query parameters. After checking `err`, use `form.Get("name")` for the first value or `form["tag"]` for all values.
- **Request validation:** `{}` decodes to a zero value, so implement `Validate() error` on your payload to require fields. `ReadJSON` calls it and returns a 422; return a `*httpx.RequestError` from it to choose the client-facing message.
- **Output errors:** `WriteJSON` serializes before committing the status. Any failure when writing to the client after headers are sent cannot be retracted.
- **Config:** Supports only *flat* exported fields with `env`, `default`, `required` tags. It intentionally does not load `.env` files, expand environment variables, handle nested structs, or connect to a secret manager. `Validate() error` is called when implemented on `*T`. An empty variable (`PORT=`) counts as unset, so you cannot override a default with an empty string. All invalid fields are reported at once, without their values.
- **Pagination:** `Parse` takes a maximum offset as well as a maximum limit. Offset-based pagination can be inefficient on very large tables; cursor pagination is deliberately not included.
- **Retries:** Set `Attempts` and choose `RetryIf` carefully. `retry.Do` stops for context cancellation/deadline errors. Backoff is capped and optionally jittered. Only retry operations that are safe to repeat: prefer idempotent reads or writes protected by an idempotency key. Retrying every HTTP POST blindly can duplicate actions.
- **Server timeouts:** `httpx.Serve(ctx, addr, handler)` sets read, write and idle timeouts, limits header size, and shuts down cleanly when `ctx` is cancelled. For streaming or large transfers, extend the deadlines in the handler with `http.ResponseController`. If you build your own `http.Server`, set `ReadTimeout`: `ReadHeaderTimeout` alone does not stop a client from sending its body very slowly.
- **Cross-origin headers:** `headers.Browser` sends `Cross-Origin-Opener-Policy` and `Cross-Origin-Resource-Policy` as `same-origin` by default. Override them in `headers.Options` if you use login popups or let other sites embed your files.
- **Security:** `headers.Browser` is not CSRF protection, session management, authentication, authorization, XSS sanitization or a substitute for HTTPS. CSP is intentionally opt-in and must be designed for your assets; `headers.StaticCSP` is a ready-made strict policy for same-origin sites without JavaScript or forms. HSTS is opt-in and only appropriate when the site is always delivered over HTTPS.
- **Passwords:** `password.Hash` uses Argon2id (19 MiB, t=2, p=1) and a fresh random 16-byte salt per password, with PHC-encoded parameters. `Verify` limits parsing costs. Rate-limit authentication attempts and calibrate Argon2 memory/time for your deployment. No password complexity rules, account checks, MFA, reset emails, or complete login endpoints are provided.
- **Session cookies:** `session.Manager` always sets `__Host-session` with `Secure`, `HttpOnly`, `SameSite=Lax`, path `/` and no Domain. **HTTPS is required** (local plain-HTTP browser behavior varies). Generate new sessions on login and privilege changes; call `Replace` when an existing cookie may be present. Only token *digests* are stored, not raw bearer tokens.
- **Memory session storage:** `NewMemoryStore(maxEntries)` is process-local, capacity bounded, and **loses all sessions on restart**. It cannot share sessions among multiple replicas. Implement the `Store` interface with a persistent database if you need that. Expired records are removed opportunistically, not via a timer.
- **CSRF:** Secure/Lax cookies do not eliminate cross-site request forgery risk. Use `http.CrossOriginProtection` and/or CSRF tokens appropriately, and authenticate and authorize every sensitive operation.
- **Rate limiting:** `ratelimit` uses `x/time/rate` per key and a bounded in-memory map. It is not a distributed limiter. The default key uses the direct TCP peer IP (`RemoteAddr`), *not* untrusted `X-Forwarded-For`. Behind a reverse proxy, supply a verified key function or limit at the proxy. Use per-account and per-IP limits where appropriate. When the store is full, new keys are denied (availability trade-off).
- **Dependencies:** `golang.org/x/crypto/argon2` and `golang.org/x/time/rate` are official Go supplementary packages rather than parts of the standard library.


## Views usage

Every `.html` file under `pages/` is a page. All other files (layouts, partials) are shared by every page. Names are paths without `.html`.

```go
v, err := views.New(views.Options{
    Templates: templates, // fs.FS: layout.html, partials/card.html, pages/home.html
    Static:    static,    // fs.FS: style.css
    Reload:    cfg.Dev,   // with os.DirFS, in development only
})
if err != nil { /* a template is broken */ }

mux.Handle("GET /static/", v.Static())
mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
    if err := v.Render(w, http.StatusOK, "home", data); err != nil {
        slog.Error("render", "err", err)
        http.Error(w, "Internal Server Error", http.StatusInternalServerError)
    }
})
```

```html
<!-- layout.html -->
<link rel="stylesheet" href="{{asset "style.css"}}">
<main>{{block "main" .}}{{end}}</main>

<!-- pages/home.html -->
{{template "layout" .}}
{{define "main"}}{{template "partials/card" dict "Title" .Name "Open" true}}{{end}}
```

### Components

A capitalized file under `components/` is also a tag, usable in every page, layout, partial and component:

```html
<!-- components/Card.html -->
<article>
  <h2>{{.title}}</h2>
  {{if .badge}}<span>{{.badge}}</span>{{end}}
  <slot/>
</article>

<!-- pages/home.html -->
{{range .Products}}
  <Card title={{.Name}} badge="New"><p>{{.Description}}</p></Card>
{{end}}
```

- Values can be `title={{.Name}}`, `title="Hello {{.Name}}"`, or just `open` for `true`. The content between the tags keeps the page's own data and variables.
- `New` rejects unknown components, missing or unknown attributes, and tags that do not nest. An attribute tested with `{{if .badge}}` or `{{with .badge}}`, or with a default as in `{{or .size "md"}}`, is optional. `{{if .user.Name}}` does not make `user` optional; test `.user` first.
- A component has at most one `<slot/>`, which cannot be inside `{{if}}` or `{{range}}`, and a variable cannot be used on both sides of it. Without a slot, write `<Icon name="x"/>`.
- Attribute names are template fields, so they cannot contain `-`: use `label`, not `aria-label`.
- If a component wraps its own `<slot/>` in another component, the values it passes are evaluated twice. All others are evaluated once.
- Without capitalized files under `components/`, templates are not changed at all.

### Notes

- `RenderBlock` sends one block of a page (useful with htmx), `RenderError` falls back to plain text if the error page fails, and `Execute` writes to any `io.Writer`.
- `New` finds syntax errors, missing partials and unsafe HTML. Mistyped fields only fail with real data: render every page once in your tests, and check that the output does not contain `ZgotmplZ` (a blocked URL or CSS value).
- A missing map key is an error. Prefer structs for page data; for optional keys use `{{with index .Errors "email"}}`.
- An empty `{{define "x"}}{{end}}` does not replace a layout's default block; this is how Go templates work.
- Pass request values (CSP nonce, signed-in user) in the page data. There is no `safeHTML` function on purpose.
- URLs inside CSS files are not rewritten. They still work, and browsers check them with the server on each use. If a CDN caches static files, include the query string in its cache key.

## Retry usage

```go
err := retry.Do(ctx, retry.Options{
    Attempts: 3,
    Wait: retry.Exponential(100*time.Millisecond, 2*time.Second, true),
    RetryIf: func(err error) bool {
        return errors.Is(err, ErrTemporary)
    },
}, func(ctx context.Context) error {
    return loadExternalData(ctx) // Must be safe to repeat.
})
```

Import `github.com/esrid/utils-go/retry` (or your own module path), plus `context`, `errors` and `time` as needed.

## Background jobs

Create one pool for the application and call `Close` on shutdown to drain accepted work. Jobs live in memory and are lost on restart. Use an application context for work that should continue after an HTTP request ends.

```go
pool, err := jobs.New(4, 64) // Four workers and up to 64 waiting tasks.
if err != nil {
    return err
}
defer pool.Close()

result, err := pool.Submit(ctx, refreshCache) // func(context.Context) error
if err != nil {
    return err // Includes jobs.ErrFull when the queue is full.
}
// Other work can run here.
return <-result
```

For periodic work, `pool.Every(ctx, time.Minute, refreshCache)` blocks until cancellation, shutdown or a task error. It waits one minute before the first run and after each completion. A full queue skips that run.

## Password example

```go
encoded, err := password.Hash("correct horse battery staple")
if err != nil { /* handle error */ }

ok, err := password.Verify("correct horse battery staple", encoded)
if err != nil { /* handle malformed hash error */ }
// Only log the user in when ok is true.

upgrade, err := password.NeedsRehash(encoded) // call after a successful Verify
_ = upgrade
_ = err
```

## Session example

```go
store, err := session.NewMemoryStore(10_000)
if err != nil { /* handle error */ }
sessions, err := session.New(store, 7*24*time.Hour)
if err != nil { /* handle error */ }

// After verifying credentials, BEFORE writing response headers:
err = sessions.Replace(r.Context(), w, r, user.ID)
// On subsequent requests: record, err := sessions.Read(r.Context(), r)
// On logout: err := sessions.Revoke(r.Context(), w, r)
```

Imports: `github.com/esrid/utils-go/password`, `github.com/esrid/utils-go/session`, and `time` as needed.

## Rate limiting example

```go
limiter, err := ratelimit.New(ratelimit.Config{
    Rate: rate.Every(6*time.Second), // Average: 10 requests/minute per key
    Burst: 5,
    MaxEntries: 10_000,
    IdleTTL: 15*time.Minute,
    // Key defaults to direct TCP peer IP. Set Key explicitly after trusted proxy auth.
})
if err != nil { /* handle error */ }

// Apply only to routes needing this limit, e.g. login or password reset.
http.Handle("/login", limiter.Middleware(loginHandler))
```

Imports: `github.com/esrid/utils-go/ratelimit`, `golang.org/x/time/rate`, `time`, `net/http` as needed.

## Security limitations

These packages do **not** make a complete authentication system. Account registration/login, password reset, email verification, DB migrations, authorization, CSRF integration, account lockout strategies, secure logging, and abuse monitoring remain application responsibilities. For production authentication, evaluate a maintained authentication/session solution as well. Argon2id hashing allocates about 19 MiB per concurrent operation; control concurrent login attempts and benchmark cost on the deployment hardware.

## Deliberately excluded

- Generic cache, circuit breaker, distributed locks, event buses and worker pools.
- Wrappers around `maps`, `slices`, `time`, `slog`, `crypto/rand`, `database/sql`, `http.ServeMux` or native CSRF origin protection.
- View/templates because a JSON API and server-rendered HTML app need different approaches.

## Verification

Tests for all packages are included. Run them with Go 1.27.5+ for the real `encoding/json/v2`, Argon2id and rate-limiter integrations. A local Go 1.23 compatibility run can exercise isolated packages but **does not validate the full Go 1.27.5 module**.
