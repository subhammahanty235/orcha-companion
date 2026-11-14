import type {
  Appearance,
  Bangs,
  Boundary,
  Bust,
  ChatFrequency,
  CommunicationStyle,
  Face,
  Figure,
  Hairstyle,
  MemoryType,
  Outfit,
  Personality,
  RelationshipMode,
  Traits,
  VisualStyle,
} from "@/types";

// Values must match backend/internal/companion/companion.go.

export const SKIN_TONES = ["#f6d5c3", "#f6d7c3", "#eec1a2", "#e0ac8a", "#c68a62", "#a86b45", "#8a5434", "#6b3f26", "#4a2b1a"];
export const HAIR_COLORS = ["#1a1416", "#2b1a13", "#4a2c22", "#6a4128", "#a0683d", "#d8b07a", "#e9d8b4", "#8f2d2d", "#c25a7c", "#5b6fb3"];
export const EYE_COLORS = ["#4f6f9a", "#7a4b2a", "#b0782e", "#7c55c7", "#d0587d", "#2f9a95", "#3f7fd1", "#4f8a3a", "#c03a3a"];
export const OUTFIT_COLORS = ["#8fb3e0", "#c9a7eb", "#f2b8c6", "#e8e2d6", "#1f1f24", "#3d4a6b", "#7d2c3b", "#5f7f6a", "#d9a35b"];

export const HAIRSTYLES: { value: Hairstyle; label: string }[] = [
  { value: "long_wavy", label: "Long waves" },
  { value: "long_straight", label: "Long straight" },
  { value: "bob", label: "Bob" },
  { value: "ponytail", label: "Ponytail" },
  { value: "bun", label: "Bun" },
  { value: "pixie", label: "Pixie" },
  { value: "curly", label: "Curly" },
];

export const BANGS: { value: Bangs; label: string }[] = [
  { value: "side_part", label: "Side part" },
  { value: "curtain", label: "Curtain" },
  { value: "blunt", label: "Blunt fringe" },
];

export const FACES: { value: Face; label: string }[] = [
  { value: "soft", label: "Soft" },
  { value: "oval", label: "Oval" },
  { value: "heart", label: "Heart" },
  { value: "angular", label: "Defined" },
];

/** adult: needs 18+ age verification (mirrors companion.AdultOutfits). */
export const OUTFITS: { value: Outfit; label: string; adult?: boolean }[] = [
  { value: "open_shirt", label: "Open shirt" },
  { value: "sweater", label: "Sweater" },
  { value: "tee", label: "T-shirt" },
  { value: "hoodie", label: "Hoodie" },
  { value: "dress", label: "Dress" },
  { value: "blazer", label: "Blazer" },
  { value: "tank", label: "Tank top" },
  { value: "coat", label: "Coat" },
  { value: "suit", label: "Suit" },
  { value: "saree", label: "Saree" },
  { value: "nightdress", label: "Night dress", adult: true },
  { value: "bikini", label: "Bikini", adult: true },
  { value: "bralette", label: "Lace set", adult: true },
  { value: "babydoll", label: "Babydoll", adult: true },
  { value: "bodysuit", label: "Bodysuit", adult: true },
];

export const BUSTS: { value: Bust; label: string }[] = [
  { value: "", label: "Default" },
  { value: "small", label: "Small" },
  { value: "medium", label: "Medium" },
  { value: "large", label: "Large" },
];

export const FIGURES: { value: Figure; label: string }[] = [
  { value: "", label: "Default" },
  { value: "slim", label: "Slim" },
  { value: "curvy", label: "Curvy" },
];

/** Removes the adult options, for users who are not age-verified. */
export function withoutAdultOptions(a: Appearance): Appearance {
  const adultOutfit = OUTFITS.some((o) => o.adult && o.value === a.outfit);
  if (!adultOutfit && !a.bust && !a.figure && !a.full_body && !a.surprise_looks) return a;
  return { ...a, outfit: adultOutfit ? "open_shirt" : a.outfit, bust: "", figure: "", full_body: false, surprise_looks: false };
}

export const STYLES: { value: VisualStyle; label: string; hint: string }[] = [
  { value: "natural", label: "Natural", hint: "No accessories" },
  { value: "elegant", label: "Elegant", hint: "Hoop earrings & necklace" },
  { value: "sporty", label: "Sporty", hint: "Headband" },
  { value: "artsy", label: "Artsy", hint: "Round glasses" },
];

export const TRAITS: { key: keyof Traits; low: string; high: string }[] = [
  { key: "shy_confident", low: "Shy", high: "Confident" },
  { key: "introverted_extroverted", low: "Introverted", high: "Extroverted" },
  { key: "serious_playful", low: "Serious", high: "Playful" },
  { key: "calm_energetic", low: "Calm", high: "Energetic" },
  { key: "romantic_casual", low: "Romantic", high: "Casual" },
  { key: "affectionate_independent", low: "Affectionate", high: "Independent" },
  { key: "humorous_reserved", low: "Humorous", high: "Reserved" },
];

export const COMM_STYLES: { value: CommunicationStyle; label: string; hint: string }[] = [
  { value: "texting", label: "Texting", hint: "Short, casual, like a real chat" },
  { value: "warm", label: "Warm", hint: "Thoughtful replies, a few sentences" },
  { value: "witty", label: "Witty", hint: "Quick, clever, a little teasing" },
  { value: "poetic", label: "Expressive", hint: "Emotional and a bit poetic" },
];

export const LANGUAGES: { value: string; label: string }[] = [
  { value: "english", label: "English" },
  { value: "mirror", label: "Match my language" },
  { value: "hinglish", label: "Hinglish" },
  { value: "hindi", label: "Hindi" },
  { value: "spanish", label: "Spanish" },
  { value: "french", label: "French" },
  { value: "german", label: "German" },
  { value: "portuguese", label: "Portuguese" },
  { value: "italian", label: "Italian" },
  { value: "japanese", label: "Japanese" },
  { value: "korean", label: "Korean" },
  { value: "indonesian", label: "Indonesian" },
  { value: "arabic", label: "Arabic" },
];

export const BOUNDARIES: { value: Boundary; label: string }[] = [
  { value: "no_jealousy", label: "No jealousy" },
  { value: "no_swearing", label: "No swearing" },
  { value: "avoid_politics", label: "Avoid politics" },
  { value: "avoid_religion", label: "Avoid religion" },
  { value: "keep_it_light", label: "Keep it light" },
  { value: "no_pet_names", label: "No pet names" },
];

export const MODES: { value: RelationshipMode; label: string; hint: string }[] = [
  { value: "friendly", label: "Close friend", hint: "Warm, supportive companionship. No romance." },
  { value: "romantic", label: "Romantic partner", hint: "Affectionate and caring, like a partner." },
  { value: "playful", label: "Playful & flirty", hint: "Teasing, charming, flirtatious (never explicit)." },
];

export const FREQUENCIES: { value: ChatFrequency; label: string }[] = [
  { value: "relaxed", label: "Relaxed" },
  { value: "regular", label: "Regular" },
  { value: "frequent", label: "Frequent" },
];

export const INTEREST_SUGGESTIONS = [
  "Music", "Movies", "Books", "Travel", "Cooking", "Art", "Fitness", "Gaming", "Photography", "Fashion",
  "Coffee", "Nature", "Tech", "Poetry", "Dancing", "Anime",
];

export const TOPIC_SUGGESTIONS = [
  "Daily life", "Dreams & goals", "Music", "Films & shows", "Food", "Travel plans", "Work", "Philosophy", "Memes",
];

export const MEMORY_TYPES: { value: MemoryType; label: string }[] = [
  { value: "profile", label: "About you" },
  { value: "preference", label: "Preference" },
  { value: "life_event", label: "Life event" },
  { value: "shared_experience", label: "Shared moment" },
  { value: "ongoing_topic", label: "Ongoing topic" },
  { value: "milestone", label: "Milestone" },
  { value: "plan", label: "Plan" },
  { value: "summary", label: "Summary" },
];

export const DEFAULT_APPEARANCE: Appearance = {
  skin_tone: "#f6d5c3",
  hairstyle: "long_wavy",
  hair_color: "#1a1416",
  eye_color: "#4f6f9a",
  face: "oval",
  outfit: "open_shirt",
  outfit_color: "#8fb3e0",
  style: "elegant",
  bangs: "side_part",
  beauty_mark: true,
};

export const DEFAULT_PERSONALITY: Personality = {
  traits: {
    shy_confident: 55,
    introverted_extroverted: 50,
    serious_playful: 70,
    calm_energetic: 45,
    romantic_casual: 35,
    affectionate_independent: 35,
    humorous_reserved: 30,
  },
  communication_style: "texting",
  favourite_topics: [],
  language: "english",
  pet_name: "",
  boundaries: [],
  boundaries_note: "",
  custom_description: "",
};


/** A few words summarising the strongest traits, e.g. "Playful · Confident". */
export function traitSummary(t: Traits, n = 3): string[] {
  return TRAITS.map((tr) => ({ tr, v: t[tr.key] }))
    .filter(({ v }) => Math.abs(v - 50) >= 15)
    .sort((a, b) => Math.abs(b.v - 50) - Math.abs(a.v - 50))
    .slice(0, n)
    .map(({ tr, v }) => (v < 50 ? tr.low : tr.high));
}

export function timezones(): string[] {
  try {
    const fn = (Intl as unknown as { supportedValuesOf?: (k: string) => string[] }).supportedValuesOf;
    if (fn) return fn("timeZone");
  } catch {}
  return ["UTC", "Asia/Kolkata", "Europe/London", "America/New_York", "America/Los_Angeles", "Asia/Tokyo"];
}
