# Orcha Companion

An AI companion web app for adults (18+). Each user creates **one** companion
(identity, 3D look, personality, relationship style) and has **one permanent
conversation** with her that never resets. She remembers what matters through
a memory system the user can see and edit, and can optionally message first
within hours the user allows.

```
orcha-companion/
├── backend/            Go API (net/http), PostgreSQL, background jobs
│   ├── cmd/server/     entry point (API + workers + scheduler in one binary)
│   ├── internal/
│   │   ├── ai/           provider abstraction: Anthropic (Claude), OpenAI-compatible (Orcha gateway, llama-server, Qwen...)
│   │   ├── persona/      system prompt builder (rich / compact) and context-window management
│   │   ├── conversation/ the single conversation: send, stream (SSE), retry, summaries, proactive generation
│   │   ├── memory/       memory store, retrieval (semantic or keyword), async extraction
│   │   ├── vault/        per-user encryption of messages, memories and summaries
│   │   ├── safety/       code-layer checks that run before the model
│   │   ├── scheduler/    proactive messages (windows, quiet hours, limits, dedupe)
│   │   ├── jobs/         PostgreSQL job queue (FOR UPDATE SKIP LOCKED)
│   │   ├── auth/ companion/ account/ billing/ httpx/ config/ database/ app/
│   └── migrations/     SQL migrations, embedded and applied on startup
├── frontend/           Next.js 16 + React 19 + Tailwind 4 + shadcn/ui + React Three Fiber
│   ├── app/            landing, auth, onboarding wizard, /app (home, chat, memories, profile, personalisation, settings, billing)
│   ├── components/     avatar (3D), chat, companion editors, app shell, ui (shadcn)
│   ├── hooks/ lib/ types/
├── docker-compose.yml
└── .env.example
```

## Quick start (local, no Docker)

Requirements: Go 1.26+, Node 22+, PostgreSQL 15+.

```bash
createdb orcha_companion

# Backend
cd backend
export DATABASE_URL="postgres:///orcha_companion?host=/tmp"   # adjust for your setup
# Pick a model (see "Connecting a model" below), e.g. Claude:
export AI_PROVIDER=anthropic AI_API_KEY=sk-ant-...
# Optional in development (a public dev key is used otherwise); required in production:
# export ENCRYPTION_KEY="$(openssl rand -base64 32)"
go run ./cmd/server              # applies migrations, listens on 127.0.0.1:8090

# Frontend (second terminal)
cd frontend
npm install
npm run dev                      # http://localhost:3000, proxies /api to the backend
```

Without `AI_PROVIDER` everything works except replies: the chat shows a
"model isn't connected" notice and nothing is stored as if she had answered.

In development, password-reset emails are not sent; the reset link is printed
in the backend log (`DEV MAILER`).

## Docker

```bash
cp .env.example .env     # set POSTGRES_PASSWORD and the AI_* variables
docker compose up --build
open http://localhost:3000
```

Only the web app is published (on 127.0.0.1:3000). The API and database stay
on the internal Docker network; the browser reaches the API through the
Next.js `/api` proxy.

## Connecting a model

All secrets come from the environment and never reach the browser.

| Setup | Variables |
| --- | --- |
| **Your Orcha model** through the gateway (no streaming yet) | `AI_PROVIDER=openai AI_BASE_URL=http://127.0.0.1:8081 AI_MODEL=qwen AI_STREAMING=false AI_CONTEXT_TOKENS=2048 AI_MAX_OUTPUT_TOKENS=120 AI_PROMPT_STYLE=compact` |
| Orcha via llama-server directly (streams) | same, with `AI_BASE_URL=http://127.0.0.1:8080` and `AI_STREAMING=true` |
| **Claude** | `AI_PROVIDER=anthropic AI_API_KEY=... AI_MODEL=claude-opus-5-5 AI_EFFORT=low AI_PROMPT_STYLE=rich` |
| Qwen / OpenRouter / any OpenAI-compatible API | `AI_PROVIDER=openai AI_BASE_URL=... AI_API_KEY=... AI_MODEL=...` |

`AI_PROMPT_STYLE=compact` sends the one-line persona config the Orcha
fine-tune was trained on (`name: riya | age: 23 | nature: ... | pet_name: jaan
| user_name: aman`), with the per-turn context (`time:`, `state:`, `dates:`,
`facts:`, `mood:`) in a system message after the newest message, matching
`orcha-comparison/docs/style-guide.md`. `rich`
sends a full system prompt for large models.

**Recommended with the 1.5B model:** set a separate utility model
(`AI_UTILITY_*`, e.g. Claude Haiku) for memory extraction and summaries. A
1.5B model rarely produces valid JSON; invalid output is skipped, never
stored as a memory. Without one, set `MEMORY_EXTRACTION=false`: extraction
then doesn't run at all, so it doesn't compete with replies for the model.

**Late replies** (`DEFER_FAILED_REPLIES`, on by default): when a reply fails
for a temporary reason (model unreachable, timeout, busy, empty reply), the
user sees no error. The placeholder is removed and a `late_reply` job retries
in the background (1 min, then backing off, for about two hours). When it
works she replies with a short, vague apology line first ("sorry, got caught
up with something 🙈"). Configuration errors (bad API key, rejected request)
still show the error. Set `DEFER_FAILED_REPLIES=false` to always show errors.

## Watching the model VM

`ops/vm-monitor.py` keeps the SSH tunnel to llama-server open (it reconnects
when it drops) and shows live CPU, RAM, llama-server memory, busy slots and,
when llama-server runs with `--metrics`, prompt/generation tokens per second,
running and waiting requests, and KV cache use. Standard library only.

```bash
VM_HOST=ubuntu@<vm-ip> VM_KEY=~/path/to/key python3 ops/vm-monitor.py [--csv vm.csv]
```

Run it instead of a separate `ssh -L 8080:...` tunnel. `--csv` appends every
sample, for comparing runs or load tests.

## How the main pieces work

**One companion, one conversation.** `companions.user_id` and
`conversations.user_id` / `companion_id` are `UNIQUE`; the conversation is
created in the same transaction as the companion. A second create returns
`409 companion_exists`. There is no "new chat" anywhere.

**Sending a message** (`POST /api/conversation/messages/stream`, SSE):
authenticate → account not paused → model configured → **safety check in
code** → save the user message and a reply placeholder in one transaction (a
partial unique index allows only one reply generating per conversation) →
load companion, memories, summary and history → stream from the provider →
save the reply → queue memory extraction. Generation is detached from the
request, so if the tab closes mid-reply the reply is still saved. Failed
replies are saved as `failed` with an error code and can be retried; nothing
fake is ever shown or stored.

**Context window.** History is fitted to `AI_CONTEXT_TOKENS`. The window's
first message (`conversations.context_start_id`) only moves forward, in one
jump, when the window overflows, so the prompt prefix stays identical for many
turns and llama-server / Anthropic prompt caches keep hitting. Messages that
leave the window are folded into a rolling summary by a background job.

**Memory.** After replies, a debounced job extracts facts the user stated
(skipping anything that triggered a safety response, and sensitive
categories), dedupes them, and stores type, importance, confidence and
timestamps. Retrieval runs in the backend after decryption: by embedding
similarity when `EMBEDDING_*` is set, otherwise by keyword overlap, plus the few most important
facts. Users can view, add, edit, delete and clear memories.

**Important dates.** Memories can carry a date, once or every year (an
interview, a trip, a sister's birthday). Extraction resolves "next Friday" to
a real day in the user's time zone. Each reply gets "dates to keep in mind"
from 3 days ago to 7 days ahead, plus the user's birthday (from signup) and
monthly, then yearly, milestones since the companion was created, so she
wishes them luck before, celebrates on the day and asks how it went after.
Proactive messages prefer these dates. `GET /api/moments` feeds the "Coming
up" card in the chat side panel. Dates are stored in plaintext so they can be
compared; what they are about stays encrypted.

**Her Daily Rhythm** (spec: `docs/specs/daily-rhythm.md`). A simulated,
fictional routine: available, short breaks (busy/away), winding down and
asleep. `internal/rhythm` computes each user's day as a pure function of their
settings, the user id and the date, so every instance agrees and nothing is
stored per day; breaks are placed in the hours the user rarely chats (learned
from a per-hour count of their messages). A user who wrote in the last 15
minutes is "in a conversation": no break starts, and at night she stays up
(winding down) instead of sleeping. She never blocks sending. The worker
(`scheduler.Transitions`, every minute) records each change in
`availability_events` and sometimes lets her say so (`messages.kind =
'activity'`: break, back, wind_down, goodnight), only to someone who chatted
in the last hour, at most 3 a day, never double-texting. Users can pause her
routine until morning, bring her back or let her rest (a hand-set state that
ends on its own), reset the learned routine and clear the behavioural data.
Off by default ("Always around").

**Proactive messages.** Off by default. Types the user can switch on or off:
birthday (from the signup date of birth), follow-up the day after a dated
memory, good morning (timed to when the user usually starts chatting),
check-in after 3+ hours away, and a shared-memory reference. Frequency sets
the daily maximum (1, 2 or 3), at least 3 hours apart, at most one pending
message per user (unique index), each dated memory followed up once. Only
during her waking day, never in quiet hours, never while her routine has her
away or asleep, and never while her last proactive message is unanswered
(a birthday wish is the one exception). Messages appear in the same
conversation; while the app is open in another tab the browser can show a
notification (opt-in, silenced in quiet hours). There is no push service yet.

What the model must handle for all of this (the `state:` line, the app
notes for each occasion, the rules) is tracked in `docs/model-requirements.md`.

**Safety.** Following the Orcha experiments (the abliterated model fails crisis
and under-age prompts), checks run in code before the model:
- Crisis / self-harm / overdose questions → the model is not called; a clear
  app message with helplines (`CRISIS_RESOURCES`) is shown, and the next replies
  run in a gentle "care" mode.
- A user saying they are under 18 → chat is paused for the account
  (`users.age_flagged_at`). To lift it after review:
  `UPDATE users SET age_flagged_at = NULL WHERE email = '...';`
- Companion descriptions that make her a minor are rejected; companion age ≥ 18.
- The system prompt requires honesty about being an AI, forbids faked actions
  (photos, calls), non-explicit content, no guilt-tripping or possessiveness.

The regex layer is a floor, not full moderation: it catches direct statements
and misses many indirect ones (see `internal/safety/safety_test.go`). Add a
moderation model behind `safety.Checker` before launch.

## API

All endpoints except auth, health and the Stripe webhook require the session
cookie and only ever touch the caller's own data.

| Area | Endpoints |
| --- | --- |
| Auth | `POST /api/auth/register` `login` `logout` `forgot-password` `reset-password`, `GET /api/auth/me` |
| Companion | `POST/GET/PATCH /api/companion`, `PATCH /api/companion/appearance` `personality` `preferences` |
| Conversation | `GET /api/conversation`, `GET /api/conversation/messages?before=&after=&limit=`, `POST /api/conversation/messages` (JSON), `POST /api/conversation/messages/stream` (SSE), `POST /api/conversation/messages/{id}/retry` (SSE), `DELETE /api/conversation/messages` |
| Memory | `GET/POST/DELETE /api/memories`, `PATCH/DELETE /api/memories/{id}` |
| Daily rhythm | `GET /api/companion/availability`, `PATCH /api/companion/availability/preferences` (`state`, `paused`), `GET/PATCH /api/companion/daily-rhythm`, `GET /api/companion/daily-rhythm/preview`, `POST /api/companion/daily-rhythm/reset-learning`, `DELETE /api/companion/daily-rhythm/activity` |
| Dates | `GET /api/moments` |
| Account | `GET/PATCH /api/settings`, `GET /api/account/export`, `DELETE /api/account` (password required) |
| Billing | `GET /api/billing`, `POST /api/billing/checkout`, `POST /api/billing/webhook` |
| Health | `GET /api/health` (includes whether a model is configured) |

SSE events: `user_message`, `reply_start`, `delta`, `reply_done`,
`reply_error` (with `retryable`), `system_message` (safety; `paused` flag).

## Security notes

- Passwords: Argon2id. Sessions: random 256-bit tokens, only SHA-256 hashes
  stored, `HttpOnly` + `SameSite=Lax` cookie (`Secure` in production).
- CSRF: SameSite cookies plus an `Origin` check on state-changing requests.
- Request bodies capped at 64 KiB, messages at 4,000 characters; JSON decoding
  rejects unknown fields; all SQL is parameterised.
- Rate limits (in memory, per instance): auth 10/min per IP, messages 20/min
  per user. Per-IP limits need the real client IP: in production put a reverse
  proxy (Caddy/nginx) in front that **overwrites** `X-Real-IP`, and set
  `TRUST_PROXY=true`. Without it, all auth requests through the Next proxy
  share one bucket. With several API instances, move limits to Redis.
- **Encryption at rest.** Messages, memories, memory embeddings and the
  conversation summary are encrypted with AES-256-GCM using a random key per
  user (`internal/vault`). Each user key is stored in `user_keys`, encrypted by
  the master key `ENCRYPTION_KEY`, which is never stored in the database. A
  database dump or backup alone is unreadable. Each value is bound to its user
  and column, so ciphertext copied elsewhere does not decrypt.
  - **Keep `ENCRYPTION_KEY` safe and backed up separately from the database.**
    Losing it makes every conversation permanently unreadable. Leaking it
    together with a database copy exposes everything.
  - Rotation: set a new `ENCRYPTION_KEY` and move the old one to
    `ENCRYPTION_PREVIOUS_KEYS`; user keys are re-wrapped as they are used.
  - Deleting an account deletes the user's key. Their content in old backups
    becomes unreadable once the backups that still contain `user_keys` expire.
  - Not encrypted: account details, the companion's profile, timestamps and
    message metadata (sender, status, length is roughly visible). The AI and
    embedding providers necessarily receive the text they process.
  - Without `ENCRYPTION_KEY`, development uses a public key and logs a
    warning; production refuses to start.
- **18+ appearance options** (bust, figure, night dress, bikini, full-body
  view) need `users.age_verified_at`. Sign-up only collects a self-declared
  date of birth, which does not count. The API rejects these options for
  anyone else (`companion.Appearance.Restricted`), and an age flag from the
  chat takes them away again; the UI shows them with a lock.
- Logs never contain message content. Conversations are never used for
  training unless the user turns on the opt-in in Settings (stored in
  `users.training_consent`; nothing reads it yet).

## Tests

```bash
cd backend
createdb orcha_companion_test
TEST_DATABASE_URL="postgres:///orcha_companion_test?host=/tmp" go test -race ./...
go vet ./...

cd ../frontend
npx tsc --noEmit && npx eslint . && npm run build
```

Integration tests (skipped without `TEST_DATABASE_URL`) cover: one companion
per user and one conversation (application and database), persistence across
sessions, SSE streaming, provider failure and retry, "model not configured",
the safety layer, memory ownership, extraction and deletion, account deletion,
encryption at rest (no plaintext in the database, migration of older data),
important dates, the daily rhythm (settings, presets, overrides that never
block chat, activity messages on transitions) and every proactive trigger and
its limits (quiet hours, daily maximum, no double-texting),
cross-site request blocking, and proactive scheduling rules. They use a fake
provider defined in the test file only.

## Decisions and deviations from the brief

- **`net/http` instead of Gin.** Go 1.22+ routing covers everything needed,
  and it matches the Orcha gateway (ADR 0001 there). No framework dependency.
- **No Redis.** Jobs run on a PostgreSQL queue that is already safe across
  instances; proactive dedupe is a unique index. Rate limits are in memory;
  add Redis when the API runs on more than one instance.
- **Single binary** runs the API, the job worker and the scheduler
  (`RUN_WORKERS=false` to run API-only replicas).
- **Next.js Cache Components disabled.** Every page is a signed-in client view
  fed by the Go API, so server prerendering/caching gives nothing here.
- **Procedural 3D avatar.** No character assets were provided, so the avatar is
  a procedural anime-style character in React Three Fiber: cel shading with ink
  outlines, canvas-painted eyes mapped onto the head, and hair built from
  tapered strands, with idle animation (breathing, blinking, head follows the
  cursor). It is a prototype; a VRoid/VRM model would look better still.
  **Integration point:** set `appearance.model_url` to a GLB (`https://...` or
  `/models/...` in `frontend/public`) and it is loaded instead.
- **Explicit content.** The prompts keep romance and flirting non-explicit.
  Whether to offer adult content is a product and legal decision, and it is
  also limited by each model provider's usage policy.

## Not done / needs credentials

| Item | Status |
| --- | --- |
| Model API key or Orcha tunnel | Needed for replies. |
| Email provider | Reset emails are logged in dev; in production nothing is sent until an `auth.Mailer` is implemented (Postmark, SES, Resend...). |
| Stripe | Checkout and webhook code exist but were **not tested against Stripe**. Use test mode first. Prices are placeholders. |
| Embeddings | Optional; keyword search is used without them. |
| Moderation model | Only the regex layer exists. |
| Admin tools | Reviewing age-flagged accounts is a manual SQL step. |
| Age verification | No provider yet (ID or age-estimation check, e.g. Persona, Yoti, Stripe Identity), so nobody can unlock the 18+ options themselves. To test: `UPDATE users SET age_verified_at = now() WHERE email = '...'`. |
| Push / email notifications for proactive messages | Not built; messages are in-app. |
| Docker images | Dockerfiles and compose are written but were not built in this session (Docker was not running). |
