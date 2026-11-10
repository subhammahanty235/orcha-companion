-- Semantic memory with pgvector, if the extension is installed on the server.
-- Without it the app falls back to full-text memory search, so this migration
-- must not fail when pgvector is missing.
DO $$
BEGIN
    CREATE EXTENSION IF NOT EXISTS vector;
EXCEPTION WHEN OTHERS THEN
    RAISE NOTICE 'pgvector is not available (%); semantic memory search is disabled', SQLERRM;
END
$$;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'vector') THEN
        -- No fixed dimension, so the embedding model can change; rows store
        -- embedding_model and queries compare only matching rows. Per-user
        -- memory counts are small, so an exact scan filtered by user_id is
        -- fast enough and no ANN index is needed yet.
        ALTER TABLE memories ADD COLUMN IF NOT EXISTS embedding vector;
    END IF;
END
$$;
