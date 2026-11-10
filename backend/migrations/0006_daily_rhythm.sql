-- Her Daily Rhythm: simulated availability, routine settings and typed
-- proactive messages (docs/specs/daily-rhythm.md).

-- Routine. Times are minutes after local midnight. Adaptive availability is
-- off by default ("Always around") so nothing changes for existing users.
ALTER TABLE user_rhythm
    ADD COLUMN adaptive_enabled   boolean  NOT NULL DEFAULT false,
    ADD COLUMN wake_minute        smallint NOT NULL DEFAULT 480  CHECK (wake_minute BETWEEN 0 AND 1439),
    ADD COLUMN sleep_minute       smallint NOT NULL DEFAULT 1380 CHECK (sleep_minute BETWEEN 0 AND 1439),
    ADD COLUMN night_routine      boolean  NOT NULL DEFAULT true,
    ADD COLUMN breaks_enabled     boolean  NOT NULL DEFAULT true,
    ADD COLUMN break_frequency    text     NOT NULL DEFAULT 'balanced' CHECK (break_frequency IN ('less', 'balanced', 'more')),
    -- "Pause adaptive behaviour": she stays available until this time.
    ADD COLUMN paused_until       timestamptz,
    -- A state the user set by hand ("let her rest", "bring her back").
    ADD COLUMN override_state     text CHECK (override_state IN ('available', 'away', 'sleeping')),
    ADD COLUMN override_until     timestamptz,
    -- Proactive preferences.
    ADD COLUMN proactive_frequency text   NOT NULL DEFAULT 'minimal' CHECK (proactive_frequency IN ('minimal', 'balanced', 'frequent')),
    ADD COLUMN proactive_kinds     text[] NOT NULL DEFAULT '{morning,birthday,follow_up,check_in,memory}',
    ADD COLUMN quiet_suppress_notifications boolean NOT NULL DEFAULT true,
    -- Learned routine: how often the user wrote in each local hour (0-23),
    -- halved now and then so recent habits count most.
    ADD COLUMN activity_hours     integer[] NOT NULL DEFAULT array_fill(0, ARRAY[24]),
    -- The state the transition worker last acted on.
    ADD COLUMN last_state         text NOT NULL DEFAULT 'available',
    ADD COLUMN last_state_at      timestamptz;

-- The daily maximum now follows the frequency (minimal 1, balanced 2,
-- frequent 3), and the proactive window is her waking day, so the old
-- free-form columns go.
UPDATE user_rhythm SET proactive_frequency = CASE
    WHEN max_proactive_per_day >= 3 THEN 'frequent' WHEN max_proactive_per_day = 2 THEN 'balanced' ELSE 'minimal' END;
ALTER TABLE user_rhythm DROP COLUMN max_proactive_per_day, DROP COLUMN preferred_start_hour, DROP COLUMN preferred_end_hour;

-- Activity messages ("taking a break", "goodnight") live in the same
-- conversation. occasion says why a companion message was sent unprompted.
ALTER TABLE messages DROP CONSTRAINT messages_kind_check;
ALTER TABLE messages ADD CONSTRAINT messages_kind_check CHECK (kind IN ('chat', 'proactive', 'activity', 'safety', 'notice'));
ALTER TABLE messages ADD COLUMN occasion text NOT NULL DEFAULT '';

ALTER TABLE proactive_messages
    ADD COLUMN trigger   text NOT NULL DEFAULT 'check_in'
        CHECK (trigger IN ('morning', 'birthday', 'follow_up', 'check_in', 'memory')),
    ADD COLUMN memory_id uuid REFERENCES memories(id) ON DELETE SET NULL;

-- History of her simulated state changes (behavioural data the user can clear).
CREATE TABLE availability_events (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    from_state  text NOT NULL,
    to_state    text NOT NULL,
    reason      text NOT NULL DEFAULT '',
    message_id  bigint REFERENCES messages(id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX availability_events_user_idx ON availability_events (user_id, created_at DESC);
