-- Core schema. gen_random_uuid() is built into PostgreSQL 13+.

CREATE TABLE users (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email             text NOT NULL,
    password_hash     text NOT NULL,
    display_name      text NOT NULL DEFAULT '',
    date_of_birth     date NOT NULL,
    -- Self-attested 18+ confirmation at signup. The application rejects
    -- registrations where date_of_birth is less than 18 years ago.
    age_confirmed_at  timestamptz NOT NULL,
    -- Set by the safety layer when the user says they are under 18. Chat is
    -- paused until someone reviews the account (see README).
    age_flagged_at    timestamptz,
    -- Opt-in only. Conversations are never used for training without it.
    training_consent  boolean NOT NULL DEFAULT false,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_email_len CHECK (char_length(email) BETWEEN 3 AND 254)
);
CREATE UNIQUE INDEX users_email_lower_key ON users (lower(email));

CREATE TABLE sessions (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash    bytea NOT NULL UNIQUE,
    user_agent    text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    expires_at    timestamptz NOT NULL
);
CREATE INDEX sessions_user_idx ON sessions (user_id);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);

CREATE TABLE password_resets (
    token_hash  bytea PRIMARY KEY,
    user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at  timestamptz NOT NULL,
    used_at     timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX password_resets_user_idx ON password_resets (user_id);

-- One primary companion per user: user_id is UNIQUE.
CREATE TABLE companions (
    id                        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id                   uuid NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    name                      text NOT NULL,
    age                       integer NOT NULL CHECK (age BETWEEN 18 AND 120),
    biography                 text NOT NULL DEFAULT '',
    nationality               text NOT NULL DEFAULT '',
    occupation                text NOT NULL DEFAULT '',
    interests                 text[] NOT NULL DEFAULT '{}',
    personality_config        jsonb NOT NULL DEFAULT '{}',
    appearance_config         jsonb NOT NULL DEFAULT '{}',
    relationship_preferences  jsonb NOT NULL DEFAULT '{}',
    created_at                timestamptz NOT NULL DEFAULT now(),
    updated_at                timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT companions_name_len CHECK (char_length(name) BETWEEN 1 AND 40)
);

-- One permanent conversation per user and per companion. Created in the same
-- transaction as the companion, never on page load.
CREATE TABLE conversations (
    id                          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id                     uuid NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    companion_id                uuid NOT NULL UNIQUE REFERENCES companions(id) ON DELETE CASCADE,
    -- Rolling summary of messages with id <= summary_through_id.
    summary                     text NOT NULL DEFAULT '',
    summary_through_id          bigint NOT NULL DEFAULT 0,
    -- First message id sent to the model. It only moves forward, in jumps,
    -- so the prompt prefix stays stable for prompt caching.
    context_start_id            bigint NOT NULL DEFAULT 0,
    -- Memory extraction has processed messages with id <= memory_through_id.
    memory_through_id           bigint NOT NULL DEFAULT 0,
    created_at                  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE messages (
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    conversation_id  uuid NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    sender_type      text NOT NULL CHECK (sender_type IN ('user', 'companion', 'system')),
    -- chat: normal turn; proactive: companion-initiated; safety: code-layer
    -- safety response; notice: other system notifications.
    kind             text NOT NULL DEFAULT 'chat' CHECK (kind IN ('chat', 'proactive', 'safety', 'notice')),
    content          text NOT NULL DEFAULT '',
    status           text NOT NULL DEFAULT 'complete' CHECK (status IN ('complete', 'streaming', 'failed')),
    error_code       text NOT NULL DEFAULT '',
    -- For a companion reply: the user message it answers.
    reply_to_id      bigint REFERENCES messages(id) ON DELETE SET NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT messages_content_len CHECK (char_length(content) <= 20000)
);
CREATE INDEX messages_conversation_idx ON messages (conversation_id, id);
-- At most one reply being generated per conversation at a time.
CREATE UNIQUE INDEX messages_one_streaming_idx ON messages (conversation_id) WHERE status = 'streaming';

CREATE TABLE memories (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id            uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    companion_id       uuid NOT NULL REFERENCES companions(id) ON DELETE CASCADE,
    memory_type        text NOT NULL CHECK (memory_type IN
                         ('profile', 'life_event', 'preference', 'summary',
                          'shared_experience', 'ongoing_topic', 'milestone')),
    content            text NOT NULL CHECK (char_length(content) BETWEEN 1 AND 500),
    importance         real NOT NULL DEFAULT 0.5 CHECK (importance BETWEEN 0 AND 1),
    confidence         real NOT NULL DEFAULT 0.8 CHECK (confidence BETWEEN 0 AND 1),
    source             text NOT NULL DEFAULT 'extracted' CHECK (source IN ('extracted', 'user')),
    source_message_id  bigint REFERENCES messages(id) ON DELETE SET NULL,
    embedding_model    text NOT NULL DEFAULT '',
    search             tsvector GENERATED ALWAYS AS (to_tsvector('simple', content)) STORED,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    last_accessed_at   timestamptz,
    expires_at         timestamptz
);
CREATE INDEX memories_user_idx ON memories (user_id, importance DESC);
CREATE INDEX memories_search_idx ON memories USING gin (search);

CREATE TABLE user_rhythm (
    user_id                    uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    timezone                   text NOT NULL DEFAULT 'UTC',
    proactive_enabled          boolean NOT NULL DEFAULT false,
    max_proactive_per_day      smallint NOT NULL DEFAULT 1 CHECK (max_proactive_per_day BETWEEN 0 AND 5),
    preferred_start_hour       smallint NOT NULL DEFAULT 9 CHECK (preferred_start_hour BETWEEN 0 AND 23),
    preferred_end_hour         smallint NOT NULL DEFAULT 21 CHECK (preferred_end_hour BETWEEN 0 AND 23),
    quiet_start_hour           smallint NOT NULL DEFAULT 23 CHECK (quiet_start_hour BETWEEN 0 AND 23),
    quiet_end_hour             smallint NOT NULL DEFAULT 8 CHECK (quiet_end_hour BETWEEN 0 AND 23),
    communication_preferences  jsonb NOT NULL DEFAULT '{}',
    last_active_at             timestamptz,
    updated_at                 timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE proactive_messages (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    companion_id  uuid NOT NULL REFERENCES companions(id) ON DELETE CASCADE,
    scheduled_at  timestamptz NOT NULL,
    local_date    date NOT NULL,
    status        text NOT NULL DEFAULT 'scheduled' CHECK (status IN ('scheduled', 'sent', 'skipped', 'failed')),
    reason        text NOT NULL DEFAULT '',
    message_id    bigint REFERENCES messages(id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    sent_at       timestamptz
);
-- No duplicate pending messages: at most one scheduled row per user.
CREATE UNIQUE INDEX proactive_one_pending_idx ON proactive_messages (user_id) WHERE status = 'scheduled';
CREATE INDEX proactive_due_idx ON proactive_messages (scheduled_at) WHERE status = 'scheduled';
CREATE INDEX proactive_user_day_idx ON proactive_messages (user_id, local_date);

-- Background jobs (memory extraction, summarisation). Claimed with
-- FOR UPDATE SKIP LOCKED, so several workers can run safely.
CREATE TABLE jobs (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind          text NOT NULL,
    payload       jsonb NOT NULL DEFAULT '{}',
    dedupe_key    text NOT NULL DEFAULT '',
    status        text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'failed')),
    attempts      integer NOT NULL DEFAULT 0,
    max_attempts  integer NOT NULL DEFAULT 5,
    run_at        timestamptz NOT NULL DEFAULT now(),
    locked_at     timestamptz,
    last_error    text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX jobs_ready_idx ON jobs (run_at) WHERE status = 'queued';
CREATE UNIQUE INDEX jobs_dedupe_idx ON jobs (kind, dedupe_key) WHERE status = 'queued' AND dedupe_key <> '';

CREATE TABLE subscriptions (
    user_id                 uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    plan                    text NOT NULL DEFAULT 'free',
    status                  text NOT NULL DEFAULT 'active',
    stripe_customer_id      text NOT NULL DEFAULT '',
    stripe_subscription_id  text NOT NULL DEFAULT '',
    current_period_end      timestamptz,
    updated_at              timestamptz NOT NULL DEFAULT now()
);
