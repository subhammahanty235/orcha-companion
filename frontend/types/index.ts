// Types mirror the Go API (backend/internal/*). Keep them in sync.

export type User = {
  id: string;
  email: string;
  display_name: string;
  age_flagged_at?: string | null;
  /** Passed an 18+ age check: unlocks the adult appearance options. */
  age_verified: boolean;
  training_consent: boolean;
  created_at: string;
};

export type Appearance = {
  skin_tone: string;
  hairstyle: Hairstyle;
  hair_color: string;
  eye_color: string;
  face: Face;
  outfit: Outfit;
  outfit_color: string;
  /** Keep her in this outfit every day (no daily look). Outfits asked for in chat still apply for the day. */
  fixed_look?: boolean;
  style: VisualStyle;
  /** Fringe; defaults to side_part when missing. */
  bangs?: Bangs;
  beauty_mark?: boolean;
  /** Integration point for a real GLB character asset. */
  model_url?: string;
  // Adult options: only for age-verified users (the API enforces it).
  bust?: Bust;
  figure?: Figure;
  /** Show her whole figure instead of the upper body. */
  full_body?: boolean;
  /** She may pick adult looks herself: lingerie some days, a towel after her shower, a bedsheet while asleep. */
  surprise_looks?: boolean;
};

/** "" is the default build. */
export type Bust = "" | "small" | "medium" | "large";
export type Figure = "" | "slim" | "curvy";

export type Hairstyle = "long_straight" | "long_wavy" | "bob" | "ponytail" | "bun" | "pixie" | "curly";
export type Face = "soft" | "oval" | "heart" | "angular";
export type Bangs = "side_part" | "curtain" | "blunt";
export type Outfit = "open_shirt" | "tee" | "hoodie" | "dress" | "blazer" | "sweater" | "tank" | "coat" | "suit" | "saree" | "nightdress" | "bikini" | "bralette" | "babydoll" | "bodysuit"
  // Only the app puts her in these (surprise looks): never chosen or asked for.
  | "towel" | "sheet";
export type VisualStyle = "natural" | "elegant" | "sporty" | "artsy";

export type Traits = {
  shy_confident: number;
  introverted_extroverted: number;
  serious_playful: number;
  calm_energetic: number;
  romantic_casual: number;
  affectionate_independent: number;
  humorous_reserved: number;
};

export type CommunicationStyle = "texting" | "warm" | "witty" | "poetic";
export type Boundary = "no_jealousy" | "no_swearing" | "avoid_politics" | "avoid_religion" | "keep_it_light" | "no_pet_names";

export type Personality = {
  traits: Traits;
  communication_style: CommunicationStyle;
  favourite_topics: string[];
  language: string;
  pet_name: string;
  boundaries: Boundary[];
  boundaries_note: string;
  custom_description: string;
};

export type RelationshipMode = "friendly" | "romantic" | "playful";
export type ChatFrequency = "relaxed" | "regular" | "frequent";

export type Relationship = {
  mode: RelationshipMode;
  chat_frequency: ChatFrequency;
};

export type Identity = {
  name: string;
  age: number;
  biography: string;
  nationality: string;
  occupation: string;
  interests: string[];
};

export type Companion = Identity & {
  id: string;
  personality: Personality;
  appearance: Appearance;
  relationship: Relationship;
  created_at: string;
  updated_at: string;
  /** What she wears today (sent with every companion response; not part of the saved appearance). */
  today?: Look;
};

/**
 * Her look for the day, on top of the saved appearance: her daily pick, an
 * outfit the user asked for in chat (until her next wake-up), or the saved
 * look when fixed_look is on.
 */
export type Look = {
  outfit: Outfit;
  outfit_color: string;
  source: "saved" | "daily" | "asked" | "shower";
  /** When this look changes during the day (her shower starts or ends); fetch it again then. */
  until?: string;
};

/** Her simulated availability. The backend decides it; the UI only shows it. */
export type PresenceState = "available" | "busy" | "away" | "resting" | "sleeping";

export type Availability = {
  state: PresenceState;
  /** always: adaptive off · override: set by the user · paused · routine · chatting: routine bent for the conversation */
  reason: "always" | "override" | "paused" | "routine" | "chatting";
  /** changing: she is getting changed into an outfit the user asked for. */
  kind?: "day" | "break" | "wind_down" | "sleep" | "changing";
  since?: string;
  until?: string;
  adaptive: boolean;
  paused_until: string | null;
  quiet_now: boolean;
  suppress_notifications: boolean;
};

export type ProactiveKind = "morning" | "birthday" | "follow_up" | "check_in" | "memory";

export type DailyRhythm = {
  adaptive: boolean;
  routine: {
    wake_time: string;
    sleep_time: string;
    night_routine: boolean;
    breaks: boolean;
    break_frequency: "less" | "balanced" | "more";
  };
  proactive: {
    enabled: boolean;
    frequency: "minimal" | "balanced" | "frequent";
    /** Read-only: follows the frequency. */
    daily_max: number;
    kinds: Record<ProactiveKind, boolean>;
  };
  quiet_hours: { start_hour: number; end_hour: number; timezone: string; suppress_notifications: boolean };
  paused_until: string | null;
  learned: { has_data: boolean; usual_hours: number[] | null };
};

export type RhythmPreviewItem = {
  time: string;
  state: PresenceState;
  kind: "day" | "break" | "back" | "wind_down" | "sleep";
  /** An illustration only; real messages are written by the model. */
  example: string;
};

export type RhythmPreset = { style: "" | "natural" | "balanced" | "always"; proactive_enabled: boolean };

/** Why she wrote unprompted. */
export type Occasion = ProactiveKind | "break" | "back" | "wind_down" | "goodnight" | "changed";

export type MessageStatus = "complete" | "streaming" | "failed";

export type Message = {
  id: number;
  sender_type: "user" | "companion" | "system";
  kind: "chat" | "proactive" | "activity" | "safety" | "notice";
  content: string;
  status: MessageStatus;
  error_code?: string;
  reply_to_id?: number;
  occasion?: Occasion;
  created_at: string;
};

/** online is false while the model server can't be reached (VM or tunnel down). */
export type AIStatus = { configured: boolean; streaming?: boolean; online?: boolean };

export type MemoryType =
  | "profile"
  | "life_event"
  | "preference"
  | "summary"
  | "shared_experience"
  | "ongoing_topic"
  | "milestone"
  | "plan";

export type Memory = {
  id: string;
  memory_type: MemoryType;
  content: string;
  importance: number;
  confidence: number;
  source: "extracted" | "user";
  created_at: string;
  updated_at: string;
  last_accessed_at: string | null;
  expires_at: string | null;
  /** YYYY-MM-DD; with recurrence "yearly" only month and day matter. */
  event_date: string | null;
  recurrence: "none" | "yearly";
};

/** A date worth knowing about: the user's birthday, a milestone with her, or a dated memory. */
export type Moment = {
  kind: "birthday" | "anniversary" | "memory";
  memory_id?: string;
  title: string;
  date: string;
  /** Negative when it already happened. */
  days_away: number;
  yearly: boolean;
};

export type Settings = {
  email: string;
  display_name: string;
  timezone: string;
  training_consent: boolean;
  created_at: string;
};

export type Billing = {
  plan: string;
  status: string;
  current_period_end: string | null;
  checkout_available: boolean;
};
