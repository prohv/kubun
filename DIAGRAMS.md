# DIAGRAMS.md

> Living ASCII architecture diagrams for Kubun. Keep aligned (<= 86 cols), accurate to the live codebase, and update whenever data flows, state machines, or request/worker sequences change.

---

## 1. System & Data Flow

```text
  ┌─────────────────────┐   HTTPS (Cookie + CSRF)   ┌────────────────────────────┐
  │ React 19 + Vite SPA │──────────────────────────▶│ Go Modular Monolith        │
  │ (apps/web)          │                           │ (cmd/api + chi)            │
  │ - TanStack Query    │◀══ WSS (/api/v1/ws) ══════│ - SecurityHeaders / CORS   │
  └─────────────────────┘                           │ - RateLimit / Auth / CSRF  │
             │                                      │ - ws.Hub (bounded queues)  │
             │ (analytics,                          │ - AI Worker (4 goroutines, │
             ▼  no message PII)                     │   timers, 0 idle polling)  │
      ┌────────────┐                                └────────────────────────────┘
      │ PostHog EU │                                   │          │          │
      └────────────┘              ┌────────────────────┘          │          │
                                  │ OIDC                          │ pgxpool  │
                                  ▼                               │ sqlc     │
                        ┌───────────────────┐                     │ goose    │
                        │ Google OAuth/OIDC │                     │          │
                        └───────────────────┘                     ▼          │
  ┌──────────────────────────────────────────────────────────────────┐       │
  │                   PostgreSQL (Source of Truth)                   │       │
  │  Core:  users, sessions, conversations, conversation_members,    │       │
  │         messages (server_managed | e2ee), invitations            │       │
  │  E2EE:  user_devices, e2ee_key_packages, e2ee_commits (CAS epoch)│       │
  │  AI:    categories, conversation_categories, consent_records,    │       │
  │         ai_processing_state, intelligence_snapshots, ai_usage,   │       │
  │         processing_jobs (FOR UPDATE SKIP LOCKED)                 │       │
  └──────────────────────────────────────────────────────────────────┘       │
                                                                             │
                                  ┌──────────────────────────────────────────┘
                                  │ RE2 + Luhn Redaction
                                  │ Strict JSON Schema (0 DB locks held)
                                  ▼
                        ┌───────────────────┐
                        │ Google Gemini API │
                        └───────────────────┘
```

---

## 2. State Machines

### A. Conversation Privacy & Consent Gate

```text
  ┌──────────────────────┐
  │ Conversation Created │
  └───┬──────────────┬───┘
      │ Direct (1:1) │ Group
      ▼              ▼
  ┌───────────┐  ┌───────────┐   DM consent revoked    ┌──────────────────┐
  │ ai=false  │  │ ai=true   │────────────────────────▶│ ai_enabled=false │
  │ (e2ee/MLS)│  │ (managed) │   (tx restores E2EE)    │ (e2ee/MLS mode)  │
  └───────────┘  └───────────┘                         └──────────────────┘

  Pre-Inference Eligibility Gate (Worker & Manual Refresh):
  ┌──────────────────────────────────────────────────────────────────────┐
  │ Eligible ONLY IF:                                                    │
  │   ai_enabled = true  AND  encryption_mode != 'e2ee'                  │
  │   AND active_members > 0  AND  granted_members == active_members     │
  │                                                                      │
  │ Ineligible ──▶ job completes as 'skipped' (cursor/snapshot intact)   │
  └──────────────────────────────────────────────────────────────────────┘
```

### B. 2-Slot AI Processing Job (`processing_jobs`)

```text
  Partial unique index: max 1 'pending' + 1 'processing' per (conv_id, key).
  Bursts coalesce in 'pending' without dropping an in-flight 'processing' job.

                      ClaimNextJob (SKIP LOCKED, 90s lease)
  ┌─────────┐ ──────────────────────────────────────────────────▶ ┌────────────┐
  │ pending │                                                     │ processing │
  └─────────┘ ◀────────────────────────────────────────────────── └────────────┘
       ▲         Stale lease (locked_until < now())                 │   │   │
       │                                                            │   │   │
       │  Retryable err & attempts < 3                              │   │   │
       └─ (backoff: 30s ─▶ 2m ─▶ 10m; old snapshot kept) ───────────┘   │   │
                                                                        │   │
          Success (snapshot, cursor, ai_usage, WS, hasMore─▶pending)    │   │
          OR Ineligible / Empty (ai_usage='skipped')                    │   │
       ┌────────────────────────────────────────────────────────────────┘   │
       ▼                                                                    │
  ┌───────────┐                                                             │
  │ completed │     Non-retryable (400/safety) OR attempts >= 3             │
  └───────────┘     (old snapshot & cursor preserved)                       ▼
                                                                    ┌─────────────┐
                                                                    │ dead_letter │
                                                                    └─────────────┘
```

---

## 3. Sequence Flows

### A. Authentication & WebSocket Connection

```text
  ┌────────┐         ┌────────┐         ┌────────────┐         ┌─────────────┐
  │ Client │         │ Go API │         │ PostgreSQL │         │ Google OIDC │
  └───┬────┘         └───┬────┘         └─────┬──────┘         └──────┬──────┘
      │ GET /auth/google │                    │                       │
      ├─────────────────▶│                    │                       │
      │ 302+state cookie │                    │                       │
      │◀─────────────────┼────────────────────┼──────────────────────▶│
      │                  │                    │                       │
      │ GET /callback    │                    │                       │
      ├─────────────────▶│ exchange + verify (state/nonce/iss/aud)    │
      │                  ├────────────────────┼──────────────────────▶│
      │                  │ TX: upsert user    │                       │
      │                  │   + session(sha256)│                       │
      │                  ├───────────────────▶│                       │
      │ Set-Cookie       │                    │                       │
      │◀─────────────────┤                    │                       │
      │                  │                    │                       │
      │ WSS /api/v1/ws   │                    │                       │
      ├─────────────────▶│ RequireAuth + Onboarded + origin check     │
      │ WS connected     │ register in ws.Hub (bounded queue)         │
      │◀─────────────────┤                    │                       │
```

### B. Messaging & Debounced Transactional Outbox

```text
  ┌────────┐         ┌────────┐         ┌────────────┐         ┌───────────┐
  │ Client │         │ Go API │         │ PostgreSQL │         │ AI Worker │
  └───┬────┘         └───┬────┘         └─────┬──────┘         └─────┬─────┘
      │ POST /messages   │                    │                      │
      ├─────────────────▶│ TX:                │                      │
      │                  │  1. check member   │                      │
      │                  │  2. seq++ (lock)   │                      │
      │                  │  3. insert msg     │                      │
      │                  │  4. read cursor    │                      │
      │                  │  5. if AI-eligible:│                      │
      │                  │     upsert pending │                      │
      │                  │     (5m debounce;  │                      │
      │                  │      0s if >=25    │                      │
      │                  │      unprocessed)  │                      │
      │                  ├───────────────────▶│                      │
      │                  │ COMMIT             │                      │
      │                  │                    │                      │
      │                  │ Schedule(convID, delay)                   │
      │                  ├────────────────────┼─────────────────────▶│
      │ 201 Created      │                    │     (resets conv     │
      │◀─────────────────┤                    │      debounce timer) │
      │ WS:              │                    │                      │
      │  message.created │ (outside DB tx)    │                      │
      │◀─────────────────┤                    │                      │
```

### C. Manual Refresh & Async AI Worker Execution

```text
  ┌────────┐       ┌────────┐       ┌────────────┐       ┌────────┐       ┌────────┐
  │ Client │       │ Go API │       │ PostgreSQL │       │ Worker │       │ Gemini │
  └───┬────┘       └───┬────┘       └─────┬──────┘       └───┬────┘       └───┬────┘
      │ POST /refresh  │                  │                  │                │
      ├───────────────▶│ check AI+consent │                  │                │
      │ 200 (if fresh) │ (free fast-path) │                  │                │
      │◀───────────────┤                  │                  │                │
      │                │ TX:              │                  │                │
      │                │  advisory lock   │                  │                │
      │                │  quota < 10/24h  │                  │                │
      │                │  insert ai_usage │                  │                │
      │                │  upsert job(now) │                  │                │
      │                ├─────────────────▶│                  │                │
      │ 202 Queued     │ Wake()           │                  │                │
      │◀───────────────┼──────────────────┼─────────────────▶│                │
      │                │                  │                  │                │
      │                │                  │ ClaimNextJob     │                │
      │                │                  │◀─────────────────┤ (SKIP LOCKED,  │
      │                │                  │ LoadJobContext   │  90s lease)    │
      │                │                  │◀─────────────────┤ (consent+prev  │
      │                │                  │                  │  <=500m/50k ch)│
      │                │                  │                  │── Redact      ─┤
      │                │                  │                  │   (RE2+Luhn)   │
      │                │                  │                  │── Summarize ──▶│
      │                │                  │                  │   (0 DB locks) │
      │                │                  │                  │◀─ strict JSON ─┤
      │                │                  │ SaveSuccess TX   │   + Sanitize   │
      │                │                  │◀─────────────────┤ (snap+cursor+  │
      │                │                  │                  │  usage+hasMore)│
      │ WS: conversation.intelligence_updated (via ws.Hub)   │                │
      │◀───────────────┼──────────────────┼──────────────────┤                │
```
