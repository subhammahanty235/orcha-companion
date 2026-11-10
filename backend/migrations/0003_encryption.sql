-- Encryption at rest for user content. Each user gets a data key, stored
-- wrapped by the master key (ENCRYPTION_KEY), which is never in the database.
-- After this file runs, a Go step (migrations/steps.go) encrypts existing
-- rows in the same transaction; 0004 then drops the plaintext columns.
CREATE TABLE user_keys (
    user_id      uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    wrapped_key  bytea NOT NULL,
    -- Which master key wrapped it (vault.KeyID), for key rotation.
    kek_id       text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- NULL means empty (a reply placeholder, a failed reply, no summary yet).
ALTER TABLE messages ADD COLUMN content_enc bytea;
ALTER TABLE memories ADD COLUMN content_enc bytea, ADD COLUMN embedding_enc bytea;
ALTER TABLE conversations ADD COLUMN summary_enc bytea;
