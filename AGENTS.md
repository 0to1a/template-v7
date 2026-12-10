# Working Rules

- Read one analog first (`user` for backend, `profile` for form patterns) and mirror its shape.
- Ambiguous spec → follow the analog and state the assumption in your summary. Ask only for auth, money, deletion, or destructive migrations.

## Overview
Full-stack template: Go 1.27 + apic (REST/JSON) + PostgreSQL (pgx, sqlc, goose) backend, React 19 + TanStack Router SPA + shadcn/ui frontend (Bun, Vite), shipped as one binary with the SPA embedded. `apic.yaml` is the single contract: it generates the Go server plumbing and the TypeScript client.

## Commands
- `make bootstrap`: the only target that installs anything (Go modules, Bun packages, Playwright Chromium). Go tests download their PostgreSQL binaries on first run.
- `make gen`: `apic generate` + `sqlc generate`. Run after any edit to `apic.yaml`, `db/queries` or `db/migrations`.
- `make check`: done-signal (= `check-go` + `check-web`). gen, web build, `apic diff`, gofmt, `go vet`, `go test`, web lint (prettier + eslint), typecheck, vitest, `go build`.
- `make docs`: rebuilds `docs/routes.json` and `docs/templates.json` (tracked) plus `docs/route-catalog.html` and `docs/screenshots/` (gitignored) from fixtures; no backend or DB needed.
- `make run` / `make build`: run the server on `$PORT` (default 8080) / produce `bin/server`.
- Targeted: `go test ./internal/<pkg>/...`; `cd web && bun run test:unit -- --run <file>`; `cd web && bun run format` fixes prettier failures.
- Go packages are `./cmd/... ./internal/... ./db ./web`, never `./...` (`web/node_modules` ships foreign `.go` files).

## Project
- Backend `internal`, contract `apic.yaml`, SQL `db/queries`, migrations `db/migrations/NNNNN_<plural>.sql` (sequential). Domain packages singular.
- Order: SQL → `apic.yaml` → `make gen` (batch edits first) → service → fixture → tests. New domain = one embedded field in `cmd/server/main.go`.
- Never edit `internal/gen/` or `web/src/lib/gen/`.
- `gen.Error(code, msg)` only for conditions the client must distinguish; otherwise return `err`. No `log.Printf` in services.

## Where to change things
| Concept | Files |
|---|---|
| Routes, request/response types, middlewares, crons | `apic.yaml` → `internal/gen/api` (Go, imported as `gen`) and `web/src/lib/gen/api.ts` |
| Schema / queries | `db/migrations/*.sql` (goose `-- +goose Up/Down`, embedded by `db/embed.go`, applied at startup by `internal/platform/database/migrate.go`); `db/queries/<domain>.sql` → `internal/gen/db` |
| Domain (analog `internal/user`) | `repository.go` (interface + sqlc adapter + own row types and sentinel errors), `service.go` (methods named after `apic.yaml` `name:`), `service_test.go` (fake repo), `repository_test.go` (real SQL via `dbtest`) |
| Test database | `internal/platform/dbtest`: `Main(m)` in `TestMain`; the first `Pool(t)` starts a throwaway PostgreSQL in the temp dir from a cached migrated snapshot (rebuilt when `db/migrations` changes), and each `Pool(t)` is the test's own freshly migrated database |
| Wiring | `cmd/server/main.go`: `service` struct, constructors, `gen.RegisterRoutes`, `gen.RunCrons` |
| Auth | `internal/auth`: `service.go` (login, refresh, logout), `otp.go`, `jwt.go` (`JWTManager`), `middleware.go` (`Middleware` → `Principal`), `firebase.go` (Google), `delivery.go` (`LoginCodeSender`), `repository.go`; SQL in `db/queries/auth.sql` |
| Health + DB cron | `internal/health/service.go` (`GetHealth`, `CheckDatabase` for cron `check-database`) |
| Env settings | `internal/platform/config/config.go` (`Config`, `Load`) + `.env.example`; the consumer validates the value in `run()` |
| Email | `internal/mail/mail.go` (SMTP from `MAIL_URL`); templates in `internal/template` |
| SPA serving | `internal/platform/server/spa.go`, `cmd/server/register_frontend.go`, `web/embed.go` |
| Pages | `web/src/routes` (file-based; `_authenticated/` is the guarded layout), UI primitives `web/src/lib/components/ui` |
| API client, tokens | `web/src/lib/client.ts` (`api`, refresh-and-replay on 401), `web/src/lib/auth.ts` |
| Route catalog | `web/docs/generate.ts`, fixtures `web/docs/fixtures` |

Extension points:
- **Endpoint**: query in `db/queries` (+ migration) → route in `apic.yaml` → `make gen` → repository method + service method (same name as the route's `name:`) → repository test in `repository_test.go` + fake-repo test in `service_test.go` → fixture entry for any page that calls it.
- **Domain**: new `internal/<singular>` package mirroring `user`, then in `cmd/server/main.go` add the type alias, the embedded field in `service`, and the constructor call.
- **Cron**: entry under `crons:` in `apic.yaml`; implement the PascalCase method (`check-database` → `CheckDatabase`) on a domain service.
- **Page**: `web/src/routes/...tsx` (under `_authenticated/` if protected) + `web/docs/fixtures/<url path>.json` (`/` → `index.json`) with `title`, `description`, `states` → `make docs`, commit `docs/routes.json`.
- **Env var**: field in `Config` + `Load`, line in `.env.example`, validation in the consuming package.
- **Email template**: `internal/template/<name>.html` + `//go:embed` and a `Render<Name>` function in `template.go` → `make docs`, commit `docs/templates.json`.

## Rules and conventions
- Services take the acting user from `req.Auth.ID` (the user's public UUID), never from a client-supplied id. Repositories expose their own structs and sentinel errors (`ErrUserNotFound`), not sqlc rows; services map sentinels to `gen.Error(gen.NotFound, ...)`.
- Queries filter `deleted_at IS NULL` (soft delete) and address users by `public_uuid`.
- Repository tests run the real SQL on `dbtest.Pool(t)` (package `TestMain` calls `dbtest.Main(m)`; migrations applied, seed admin `00000000-0000-0000-0000-000000000001` present). Service tests stay DB-free: a `fakeRepo` implementing the package's `Repository`, with status codes asserted via `errors.As(err, &st)` on `*gen.Status` (see `assertCode` in `internal/user/service_test.go`).
- Web: call the backend only through `api` from `@/lib/client`, with TanStack Query (`useQuery`/`useMutation`); `@` aliases `web/src`. Prettier uses tabs and single quotes. Vitest files are `web/src/**/*.test.ts` on jsdom.
- Generated and gitignored, never committed or edited: `internal/gen/`, `web/src/lib/gen/`, `web/src/routeTree.gen.ts`, `web/dist/*` (except `.gitkeep`).
- Fixture `api` values are response `data` payloads, or `{"$error": "<code>"}`; `web/docs/fixtures/_api.json` holds mocks shared by every route.
- Tool versions are pinned and checked by `make`: Go in `go.mod`, Bun in `web/package.json` `packageManager`, apic v0.2.0, sqlc as a `go.mod` tool. CI (`.github/workflows/ci.yml`) pins the same sqlc and apic versions separately; bump them together.

## Safety
- A route is protected only if its group has `use: [auth]`. New routes go there unless deliberately public.
- Tokens only in `web/src/lib/auth.ts`. Never log secrets. Never create/drop/reset an external PostgreSQL; tests use only the throwaway one from `internal/platform/dbtest`.

## Verify
- Fixtures in `web/docs/fixtures`, keys `"METHOD /path"`. No browser E2E tests.
- Targeted tests while editing. UI changed → `make docs` once. Last: `make check` once.
- CI runs `make check-go` and `make check-web` (the two halves of `make check`) as parallel jobs. `make docs` is not gated: run it locally after a UI change and commit `docs/routes.json`.

## alcode
- Not in the search index, use read with match: `apic.yaml` (routes, types, crons), `db/queries/*.sql`, `db/migrations/*.sql`, `Makefile`, `sqlc.yaml`, `web/docs/fixtures/**/*.json`, `internal/template/*.html`, `.github/workflows/ci.yml`.
- `internal/gen/` and `web/src/lib/gen/` are gitignored, so directory matches skip them: after `make gen`, read them by explicit file path to see generated request types and sqlc params.
- Terms → symbols: "endpoint" = `name:` in `apic.yaml` = Go method `(*Service).<Name>` with `gen.<Name>Request` = TS `api.<camelName>`; "current user" = `req.Auth` / `Principal`; "login code" / "OTP" = `generateCode`, `verifyCode`, `LoginCodeSender`; "refresh token rotation" = `issueTokens`, `hashRefreshToken`, `refreshTokens` (web); "auth guard" = `auth.Middleware` (Go), `isAuthenticated` in `web/src/routes/_authenticated.tsx`; "Google sign-in" = `FirebaseVerifier`, `getGoogleIdToken`; "route catalog" = `discoverRoutes`, `RouteFixture` in `web/docs/generate.ts`.
