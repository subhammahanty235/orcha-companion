import type { Availability, Occasion, PresenceState } from "@/types";

/**
 * Friendly copy for her simulated availability. The backend decides the
 * state; this only describes it.
 */
export const PRESENCE: Record<PresenceState, { label: string; description: (name: string) => string; dot: string; tone: string }> = {
  available: {
    label: "Here with you",
    description: (n) => `${n}'s here and ready to chat.`,
    dot: "bg-emerald-400",
    tone: "text-emerald-600 dark:text-emerald-300",
  },
  busy: {
    label: "Taking a little time",
    description: (n) => `${n}'s taking a few minutes. She'll be right back.`,
    dot: "bg-amber-400",
    tone: "text-amber-600 dark:text-amber-300",
  },
  away: {
    label: "Taking a break",
    description: () => "Taking a little break. She'll be back soon.",
    dot: "bg-amber-400",
    tone: "text-amber-600 dark:text-amber-300",
  },
  resting: {
    label: "Winding down",
    description: (n) => `${n}'s winding down for the night.`,
    dot: "bg-violet-400",
    tone: "text-violet-600 dark:text-violet-300",
  },
  sleeping: {
    label: "Resting for the night",
    description: () => "She's resting right now. You can still leave her a message.",
    dot: "bg-indigo-400",
    tone: "text-indigo-600 dark:text-indigo-300",
  },
};

/** While she changes into an outfit the user asked for (an app-set "away"). */
const CHANGING = {
  label: "Getting changed",
  description: (n: string) => `${n}'s changing into the outfit you asked for. She'll be right back.`,
};

/** Label, description and colours for her current status (getting changed has its own copy). */
export function presenceCopy(a: Availability | null) {
  const p = PRESENCE[a?.state ?? "available"];
  return a?.kind === "changing" ? { ...p, ...CHANGING } : p;
}

export function timeOf(iso: string) {
  return new Date(iso).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
}

/** One line on why she is in this state, in plain words. */
export function presenceReason(a: Availability): string {
  const until = a.until ? timeOf(a.until) : null;
  switch (a.reason) {
    case "always":
      return "Adaptive availability is off, so she's around whenever you are.";
    case "override":
      if (a.kind === "changing") return until ? "Back in a few minutes, in her new look." : "Back in a few minutes.";
      if (a.kind === "sleep") return until ? `You both said good night. She's usually up around ${until}.` : "You both said good night.";
      return until ? `You set this. It lasts until about ${until}.` : "You set this.";
    case "paused":
      return a.paused_until ? `Her routine is paused until ${timeOf(a.paused_until)}.` : "Her routine is paused.";
    case "chatting":
      return a.state === "resting" ? "It's late, but she's staying up while you talk." : "She's put her break off to keep talking with you.";
    default:
      if (!until) return "Part of her daily rhythm.";
      if (a.state === "sleeping") return `Part of her daily rhythm. She's usually up around ${until}.`;
      if (a.state === "busy" || a.state === "away") return `Part of her daily rhythm. Back around ${until}.`;
      if (a.state === "resting") return `Part of her daily rhythm. Resting from about ${until}.`;
      return "Part of her daily rhythm.";
  }
}

/** Small labels shown above messages she sent unprompted. */
export const OCCASION_LABEL: Record<Occasion, string> = {
  morning: "Good morning",
  birthday: "Your birthday",
  follow_up: "Following up",
  check_in: "Checking in",
  memory: "A shared memory",
  break: "Taking a break",
  back: "Back again",
  wind_down: "Winding down",
  goodnight: "Heading to rest",
  changed: "New look",
};
