# utils-go — minimal utilities for a normal Go web app

This intentionally **does not try to build a web framework**. It contains four small, independent packages that cover common web-app edges, without unnecessary abstractions or external dependencies.

**Requirements:** Go 1.27.5+ (latest security-patched Go 1.27 at creation, December 2026). `encoding/json/v2` is stable in Go 1.27.

## Packages

| Package | Responsibility | Why it is useful |
| --- | --- | --- |
| `httpx` | Bounded, strict request JSON decoding; JSON responses; RFC 9457 problem details | HTTP error and request conventions that `net/http` does not choose for you |
| `config` | Load a flat typed struct from environment variables, with defaults, required fields and a validation hook | Startup mistakes should fail fast |
| `pagination` | Validate `limit` and `offset` with maximum limits | Avoid subtle mistakes in list endpoints |
| `headers` | Consistent browser security headers, opt-in CSP and HSTS | Simple security defaults without pretending to solve authentication |

## Setup

1. Replace `module example.com/utils-go` in `go.mod` with your own import path, if using as a separate module. Update the imports in `example/main.go`.
2. Run `go test ./...`.
3. Run `go run ./example`.
4. Try:
   - `curl http://localhost:8080/healthz`
   - `curl 'http://localhost:8080/messages?limit=10&offset=20'`
   - `curl -i -X POST -H 'Content-Type: application/json' --data '{"text":"hello"}' http://localhost:8080/echo`

Or move the packages into your app's `internal/` directory, which I'd recommend until you need them in multiple Go projects.

## Important constraints

- **JSON v2:** Uses `encoding/json/v2`'s stable Go 1.27 API, including `RejectUnknownMembers`. JSON request bodies default to 1 MiB maximum. Decoder rejects unknown fields, duplicate JSON keys and multiple top-level JSON values, and a top-level `null`. Change the limit per handler.
- **Request errors:** `httpx.RequestError.Message` is safe to display. `Cause` is for logging; do **not** expose internal parsing or database errors to clients.
- **Request validation:** `{}` decodes to a zero value, so implement `Validate() error` on your payload to require fields. `ReadJSON` calls it and returns a 422; return a `*httpx.RequestError` from it to choose the client-facing message.
- **Output errors:** `WriteJSON` serializes before committing the status. Any failure when writing to the client after headers are sent cannot be retracted.
- **Config:** Supports only *flat* exported fields with `env`, `default`, `required` tags. It intentionally does not load `.env` files, expand environment variables, handle nested structs, or connect to a secret manager. `Validate() error` is called when implemented on `*T`. An empty variable (`PORT=`) counts as unset, so you cannot override a default with an empty string. All invalid fields are reported at once, without their values.
- **Pagination:** `Parse` takes a maximum offset as well as a maximum limit. Offset-based pagination can be inefficient on very large tables; cursor pagination is deliberately not included.
- **Server timeouts:** Set `ReadTimeout` on your `http.Server`, as the example does. `ReadHeaderTimeout` alone does not stop a client from sending its body very slowly.
- **Security:** `headers.Browser` is not CSRF protection, session management, authentication, authorization, XSS sanitization or a substitute for HTTPS. CSP is intentionally opt-in and must be designed for your assets. HSTS is opt-in and only appropriate when the site is always delivered over HTTPS.
- **No login package:** Password hashing/session management should depend on your app's login requirements and often benefit from a maintained library, not from small homemade security wrappers.

## Deliberately excluded

- Generic retry, cache, circuit breaker, distributed locks, event buses and worker pools.
- Wrappers around `maps`, `slices`, `time`, `slog`, `crypto/rand`, `database/sql`, `http.ServeMux` or native CSRF origin protection.
- View/templates because a JSON API and server-rendered HTML app need different approaches.

## Verification

The tests are included. Run with Go 1.27.5+ for the actual `encoding/json/v2` implementation. If Go 1.27 isn't available, a temporary Go 1.23 compatibility check can exercise other packages, but **does not validate the JSON v2 runtime behavior**.
