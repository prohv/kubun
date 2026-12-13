# CODEBASE.md

## Root
- `package.json`: monorepo root scripts, `husky` + `lint-staged` devDependencies
- `pnpm-workspace.yaml`: workspace config (`apps/*`)
- `lint-staged.config.mjs`: staged TS/TSX ESLint `--fix` config
- `.husky/pre-commit`: incremental `lint-staged`, `typecheck`, `gofmt -w`, and `go vet`
- `.husky/pre-push`: full frontend (`typecheck`, `lint`, `test`, `build`) and backend (`go test -race`, `go build`) gate
- `docker-compose.yml`: local PostgreSQL 17 service (`kubun-postgres`)
- `.env.example`: environment variable template (DB, API, OAuth, Gemini, Vite)
- `Makefile`: dev, DB, build, test, and sqlc shortcuts
- `DIAGRAMS.md`: living ASCII Data Flow, State Machine, and Sequence Flow diagrams

## Frontend (`apps/web`)
- `apps/web/package.json`: React 19, Vite 8, TS 6, Tailwind v4, TanStack Query, React Router, Zod, Zustand, Vitest
- `apps/web/vite.config.ts`: Vite + React + Tailwind v4 + Vitest (`jsdom`) config
- `apps/web/eslint.config.js`: ESLint 10 flat config (`typescript-eslint`, `react-hooks`, `react-refresh`)
- `apps/web/tsconfig.json`, `tsconfig.app.json`, `tsconfig.node.json`: incremental strict TypeScript config
- `apps/web/src/main.tsx`: React root with `QueryClientProvider` and `BrowserRouter`
- `apps/web/src/App.tsx`: `App()` root shell component
- `apps/web/src/App.test.tsx`: Vitest + RTL smoke test
- `apps/web/src/index.css`: Tailwind v4 `@import "tailwindcss";`
- `apps/web/src/vite-env.d.ts`: ambient `*.css` and `ImportMetaEnv` declarations
- `apps/web/src/lib/analytics.ts`: `initAnalytics()`, `identifyUser()`, `trackEvent()`, `resetAnalytics()` (PostHog, privacy-safe)
- `apps/web/src/lib/analytics.test.ts`: PostHog wrapper unit tests

## Backend (`backend`)
- `backend/go.mod`: Go 1.26.4 module (`github.com/kubun/kubun/backend`)
- `backend/sqlc.yaml`: sqlc v2 config (`pgx/v5`, `migrations/` -> `internal/platform/db`)
- `backend/internal/platform/config/config.go`: `Config`, `Load() (Config, error)` via `caarlos0/env/v11`
- `backend/internal/platform/logger/logger.go`: `New(appEnv, level)`, `HTTPMiddleware(log, appEnv)` (Zap, no sampling, skips healthchecks, prod logs 4xx/5xx or >200ms)
- `backend/internal/platform/logger/logger_test.go`: logger and HTTP middleware unit tests
- `backend/internal/platform/database/db.go`: `NewPool(ctx, databaseURL)`, `MigrateUp(ctx, pool)` (pgxpool + embedded goose)
- `backend/internal/platform/db/`: sqlc-generated `pgx/v5` queries & models from `backend/queries/*.sql`
- `backend/migrations/00001_phase1_core.sql`, `embed.go`: Phase 1 schema & embedded `FS`
- `backend/queries/users.sql`: `PingDB`, `GetUserByID` sqlc queries
- `backend/cmd/api/main.go`: `main()`, `newRouter(log, appEnv, readyCheck)`, `healthHandler`, `readyHandler` (`/healthz`, `/readyz`, DB pool + graceful shutdown)
- `backend/cmd/api/main_test.go`: `TestHealthEndpoints(t *testing.T)`
- `backend/cmd/worker/main.go`: `main()` background worker skeleton with graceful shutdown
