import type { Appearance, Companion } from "@/types";

/**
 * How she looks right now: her saved appearance with today's outfit and
 * colour (her daily look, or what the user asked for in chat). Editors show
 * the saved appearance instead, since that is what they change.
 */
export function todaysAppearance(c: Companion, asleep = false): Appearance {
  const a = c.today ? { ...c.appearance, outfit: c.today.outfit, outfit_color: c.today.outfit_color } : c.appearance;
  // Surprise looks: asleep, she is wrapped in a bedsheet.
  return asleep && a.surprise_looks ? { ...a, outfit: "sheet", outfit_color: "#e9e6f2" } : a;
}
