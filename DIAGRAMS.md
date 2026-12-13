# DIAGRAMS.md

> Living ASCII architecture diagrams for Kubun. Keep strictly minimal and update whenever data flows, state machines, or request sequences change.

---

## 1. Data Flow

```text
  [React + Vite SPA] ──(HTTPS + Cookie / WS)──▶ [Go API (chi)]
         │                                           │       │
   (PostHog EU,                                      │       ▼
    no message PII)                                  │  [Neon S3 (kubun-media)]
                                                     │   (private, presigned URLs)
                                                     ▼
                                            [Neon PostgreSQL]
                                             (source of truth)
                                                     ▲
                                                     │ (FOR UPDATE SKIP LOCKED)
  [Google Gemini API] ◀──(Redacted Batch)── [Go Worker]
```

---

## 2. State Machine (Conversation Privacy & AI Processing)

```text
  Conversation Created
    ├── Direct (1:1) ──▶ [ai_enabled=false | server_managed]
    └── Group        ──▶ [ai_enabled=true  | server_managed]
                              │
         (participant revokes consent / disables AI)
                              ▼
                     [ai_enabled=false]

  AI Processing Job (Phase 2)
    [pending] ──(worker lease)──▶ [processing] ──(valid JSON)──▶ [completed] (advance cursor)
                                       │
                             (error / timeout)
                                       ▼
                          [failed] ──(retries < max)──▶ [pending] (backoff)
                              │
                        (retries >= max)
                              ▼
                       [dead_lettered] (previous snapshot preserved)
```

---

## 3. Sequence Flow (Auth, Real-Time Messaging & Async AI)

```text
  Client                Go API              Neon Postgres        Go Worker         Gemini
    │                     │                       │                  │               │
    │──GET /auth/google──▶│                       │                  │               │
    │◀─302 Google OIDC────│                       │                  │               │
    │──GET /callback─────▶│──upsert user/session─▶│                  │               │
    │◀─Set-Cookie (HttpOnly)                      │                  │               │
    │                     │                       │                  │               │
    │──POST /messages────▶│──TX: seq++, insert───▶│                  │               │
    │                     │  + advance read cursor│                  │               │
    │◀─201 Created────────│                       │                  │               │
    │◀─WS (/api/v1/ws)────│  (active members only)│                  │               │
    │──POST /read────────▶│──monotonic cursor────▶│                  │               │
    │                     │                       │◀─claim job───────│               │
    │                     │                       │  (consent+redact)│──batch JSON──▶│
    │                     │                       │◀─save snapshot───│◀─insights─────│
    │                     │                       │  + advance cursor│               │
```
