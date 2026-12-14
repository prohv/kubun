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
- `.github/workflows/ci.yml`: GitHub Actions CI (Postgres 17, `go test -race`, `govulncheck`, frontend checks, Docker build)
- `render.yaml`, `backend/Dockerfile`: Render free-tier Web Service (distroless Go API + in-process worker) and Static SPA blueprint
- `DIAGRAMS.md`: living ASCII Data Flow, State Machine, and Sequence Flow diagrams

## Frontend (`apps/web`)
- `apps/web/package.json`: React 19, Vite 8, TS 6, Tailwind v4, TanStack Query, React Router, Zod, Zustand, Lucide icons, Vitest
- `apps/web/vite.config.ts`: Vite + React + Tailwind v4 + Vitest (`jsdom`) config
- `apps/web/eslint.config.js`: ESLint 10 flat config (`typescript-eslint`, `react-hooks`, `react-refresh`)
- `apps/web/tsconfig.json`, `tsconfig.app.json`, `tsconfig.node.json`: incremental strict TypeScript config
- `apps/web/src/main.tsx`: React root with `QueryClientProvider` and `BrowserRouter`
- `apps/web/src/App.tsx`: `App()` root auth gate (`LoginPage` → `OnboardingPage` → workspace)
- `apps/web/src/App.test.tsx`: Vitest + RTL auth flow tests
- `apps/web/src/components/Avatar.tsx`: shared initials/image circular `Avatar` component
- `apps/web/src/lib/api.ts`: `apiRequest<T>()`, `ApiError`, `API_BASE_URL` (`credentials: 'include'`)
- `apps/web/src/lib/useTheme.ts`: persisted light/dark mode hook (`useTheme`)
- `apps/web/src/features/auth/types.ts`, `useSession.ts`, `LoginPage.tsx`, `OnboardingPage.tsx`: Google OAuth + Zod username onboarding
- `apps/web/src/features/conversations/types.ts`, `api.ts`, `ProfileRail.tsx`, `ConversationSidebar.tsx`, `WorkspaceShell.tsx`, `NewGroupModal.tsx`, `JoinInviteModal.tsx`, `GroupInfoPanel.tsx`: 3-column workspace, dark navigation rail, DM lookup, groups, RBAC, and invite UI
- `apps/web/src/features/messaging/types.ts`, `api.ts`, `MessageTimeline.tsx`, `useRealtimeSync.ts`: cursor-paginated chat timeline, E2EE encryption/decryption, edit/delete, read state, and WebSocket live sync
- `apps/web/src/features/e2ee/types.ts`, `keystore.ts`, `mlsClient.ts`, `api.ts`, `KeyBackupModal.tsx`, `mlsClient.test.ts`: `ts-mls` (RFC 9420) client crypto, IndexedDB keystore, and passphrase-encrypted key backup
- `apps/web/src/features/intelligence/types.ts`, `api.ts`, `SnapshotSections.tsx`, `GlobalIntelligenceView.tsx`, `ContextualIntelligencePanel.tsx`, `Intelligence.test.tsx`: global & contextual intelligence UI, category filter/management, settings popover, and refresh quota polling
- `apps/web/src/index.css`: Tailwind v4 `@import "tailwindcss";` with class-based dark variant and Plus Jakarta Sans defaults
- `apps/web/src/vite-env.d.ts`: ambient `*.css` and `ImportMetaEnv` declarations
- `apps/web/src/lib/analytics.ts`: `initAnalytics()`, `identifyUser()`, `trackEvent()`, `resetAnalytics()` (PostHog, privacy-safe)
- `apps/web/src/lib/analytics.test.ts`: PostHog wrapper unit tests

## Backend (`backend`)
- `backend/go.mod`: Go 1.26.4 module (`github.com/kubun/kubun/backend`)
- `backend/sqlc.yaml`: sqlc v2 config (`pgx/v5`, `migrations/` -> `internal/platform/db`)
- `backend/internal/platform/config/config.go`, `config_test.go`: `Config`, `Validate()`, `Load()` via `caarlos0/env/v11`
- `backend/internal/platform/logger/logger.go`: `New(appEnv, level)`, `HTTPMiddleware(log, appEnv)` (Zap, no sampling, skips healthchecks, prod logs 4xx/5xx or >200ms)
- `backend/internal/platform/logger/logger_test.go`: logger and HTTP middleware unit tests
- `backend/internal/platform/database/db.go`: `NewPool(ctx, databaseURL)`, `MigrateUp(ctx, pool)` (pgxpool + embedded goose)
- `backend/internal/platform/db/`: sqlc-generated `pgx/v5` queries & models from `backend/queries/*.sql`
- `backend/migrations/00001_phase1_core.sql`, `00002_phase2_intelligence.sql`, `00003_phase2_worker_tuning.sql`, `00004_phase3_e2ee.sql`, `embed.go`: Phase 1, 2 & 3 schemas & embedded `FS`
- `backend/internal/platform/httpx/httpx.go`, `httpx_test.go`: `WriteJSON`, `WriteError`, `DecodeAndValidate`, `SecurityHeaders`, `CORSMiddleware`
- `backend/internal/platform/ratelimit/limiter.go`, `limiter_test.go`: `Limiter`, `New`, `Allow`, `Middleware`, `MiddlewareWithKey`, `HybridMiddleware`, `ClientIPWithProxy`
- `backend/internal/platform/maintenance/cleanup.go`, `cleanup_test.go`: `Cleaner` (hourly bounded batch purge of expired sessions & invitations)
- `backend/internal/auth/session.go`: `GenerateToken`, `HashToken`, `SetSessionCookie`, `ClearSessionCookie`, `SetOAuthStateCookie`, `VerifyOAuthStateCookie`
- `backend/internal/auth/middleware.go`: `RequireAuth(store)`, `RequireOnboarded`, `CSRFMiddleware(allowedOrigin)`
- `backend/internal/auth/google.go`, `handler.go`: `GoogleOIDCProvider`, `Handler` (`/auth/google`, `/callback`, `/session`, `/logout`)
- `backend/internal/users/handler.go`: `Handler` (`/users/username`, `/users/me`, `/users/lookup`)
- `backend/internal/conversations/store.go`, `handler.go`, `members.go`: conversations, DM deduplication, group RBAC, and leave endpoints
- `backend/internal/invitations/handler.go`: token-hashed group invitation create, list, revoke, and atomic join
- `backend/internal/messages/store.go`, `handler.go`: atomic message send, cursor history, edit/delete, monotonic read cursor, and O(1) unread
- `backend/internal/categories/handler.go`: custom category CRUD and membership-scoped conversation category assignment
- `backend/internal/consent/store.go`, `handler.go`: conversation AI settings RBAC, transactional consent audit, and live WS updates
- `backend/internal/e2ee/store.go`, `handler.go`, `handler_test.go`: zero-knowledge E2EE device registration, KeyPackage claiming, and CAS MLS commit APIs
- `backend/internal/ai/types.go`, `validate.go`, `redact.go`, `gemini.go`: `AIProvider` contract, untrusted JSON sanitizer, RE2 + Luhn PII/secret redactor, and `google.golang.org/genai` Gemini provider
- `backend/internal/worker/store.go`, `worker.go`: event-driven AI worker (`FOR UPDATE SKIP LOCKED`, debounce timers, consent gate, retries/backoff, self-enqueue batching)
- `backend/internal/intelligence/store.go`, `handler.go`: Global & Contextual intelligence reads, 24h usage, and `pg_advisory_xact_lock` manual refresh quota APIs
- `backend/internal/ws/hub.go`: `Hub`, `NewHub`, `BroadcastToUsers`, `ServeHTTP` (`coder/websocket`, CSWSH origin check, bounded queues)
- `backend/queries/users.sql`, `auth.sql`, `conversations.sql`, `invitations.sql`, `messages.sql`, `categories.sql`, `consent.sql`, `intelligence.sql`, `e2ee.sql`: `sqlc` queries
- `backend/cmd/api/main.go`: `main()`, `newRouter(log, appEnv, readyCheck)`, `healthHandler`, `readyHandler` (`/healthz`, `/readyz`, DB pool + graceful shutdown)
- `backend/cmd/api/main_test.go`: `TestHealthEndpoints(t *testing.T)`
- `backend/cmd/worker/main.go`: `main()` background worker skeleton with graceful shutdown
- `backend/test/security/security_test.go`: Postgres-backed IDOR/BOLA, CSRF, WS origin/auth, E2EE isolation, and cross-chat FK security tests
- `backend/test/integration/concurrency_test.go`: `-race` Postgres concurrency tests (sequence allocation, `SKIP LOCKED`, advisory quota, MLS epoch CAS)
