-- Plaintext content was encrypted by the 0003 step. The full-text index and
-- the pgvector column were derived from it, so they go too: memory search now
-- runs in the backend after decryption.
ALTER TABLE messages DROP COLUMN content;
ALTER TABLE memories DROP COLUMN search, DROP COLUMN content, DROP COLUMN IF EXISTS embedding;
ALTER TABLE memories ALTER COLUMN content_enc SET NOT NULL;
ALTER TABLE conversations DROP COLUMN summary;
-- Nothing uses pgvector any more.
DROP EXTENSION IF EXISTS vector;
