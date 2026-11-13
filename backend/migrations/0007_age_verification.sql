-- Verified adults (18+). Self-declared date of birth at sign-up is not
-- verification; this is set only after a real age check. Adult appearance
-- options (body shape, swimwear and nightwear, full-body view) require it.
ALTER TABLE users ADD COLUMN age_verified_at timestamptz;
