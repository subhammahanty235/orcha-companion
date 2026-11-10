-- Dated memories: plans, events and yearly dates (a sister's birthday) the
-- companion should bring up at the right time. The date stays plaintext so
-- it can be compared; what it is about stays encrypted in content_enc.
ALTER TABLE memories DROP CONSTRAINT memories_memory_type_check;
ALTER TABLE memories ADD CONSTRAINT memories_memory_type_check CHECK (memory_type IN
    ('profile', 'life_event', 'preference', 'summary', 'shared_experience', 'ongoing_topic', 'milestone', 'plan'));
ALTER TABLE memories
    ADD COLUMN event_date date,
    ADD COLUMN recurrence text NOT NULL DEFAULT 'none' CHECK (recurrence IN ('none', 'yearly'));
CREATE INDEX memories_event_idx ON memories (user_id) WHERE event_date IS NOT NULL;
