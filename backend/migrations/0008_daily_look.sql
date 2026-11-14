-- Her look for the day. Without a row (or with an old day) the app shows her
-- daily look, picked from a seed (companion.DailyLook). A row is an outfit
-- the user asked for in chat; it lasts until her next wake-up (day = the
-- wake-up date it belongs to).
CREATE TABLE companion_looks (
    user_id      uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    day          date NOT NULL,
    outfit       text NOT NULL,
    outfit_color text NOT NULL,
    updated_at   timestamptz NOT NULL DEFAULT now()
);

-- Why a hand-set state was set, shown as her status (e.g. 'changing' while
-- she changes into an outfit the user asked for). NULL = set by the user.
ALTER TABLE user_rhythm ADD COLUMN override_kind text;
