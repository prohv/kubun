# CODEBASE.md

## Root
- `package.json`: monorepo root scripts & Husky prepare hook
- `pnpm-workspace.yaml`: workspace config (`apps/*`)
- `docker-compose.yml`: local PostgreSQL 17 service (`kubun-postgres`)
- `.env.example`: environment variable template (DB, API, OAuth, Gemini, Vite)
- `Makefile`: dev, DB, build, test, and sqlc shortcuts
