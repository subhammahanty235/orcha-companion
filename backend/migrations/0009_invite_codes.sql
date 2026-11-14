-- Invite codes for sign-up (replaces the single SIGNUP_CODE env setting).
-- Managed with `server invites add|list|revoke`. A code can be limited in
-- uses and time. verifies_age marks the new user as a verified adult: the
-- owner vouches for that person, so such codes are always single-use.
CREATE TABLE invite_codes (
    code         text PRIMARY KEY CHECK (code = lower(code) AND length(code) BETWEEN 4 AND 40),
    note         text NOT NULL DEFAULT '',
    max_uses     integer CHECK (max_uses > 0),  -- NULL = unlimited
    uses         integer NOT NULL DEFAULT 0,
    verifies_age boolean NOT NULL DEFAULT false,
    expires_at   timestamptz,
    revoked_at   timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT invite_codes_age_single_use CHECK (NOT verifies_age OR max_uses = 1)
);

-- Which code each user signed up with.
ALTER TABLE users ADD COLUMN invite_code text REFERENCES invite_codes(code) ON DELETE SET NULL;
