import type { Emote } from "@/components/avatar/avatar-model";

// Picks the emote her avatar shows for one of her messages, from the words and
// emoji in it (English and Hinglish). Checked in order; happy when nothing
// else fits, as before.

const RULES: [Emote, RegExp][] = [
  ["angry", /\b(angry|mad at you|annoyed|irritated|furious|hmph+|humph|gussa|naraz|naraaz)\b|😠|😡|😤|💢/u],
  ["sad", /\b(sad|upset|hurt|lonely|crying|heartbroken|dukhi|udaas|udas|rona aa)\b|😢|😭|😔|😞|🥺/u],
  ["shy", /\b(shy|blush\w*|embarrass\w*|flustered|naked\w*|sharm\w*|sharam\w*)\b|😳|🙈|☺️/u],
  ["surprised", /\b(wow|whoa|omg|oh my god|no way|sach mein|sachi)\b|\b(really|seriously|what|kya)\?|😮|😲|😱|🤯/u],
];

// "I'm not angry", "naraz nahi hoon": a denied feeling does not count.
const DENIED = /\b(not|never|nahi|nhi|na)\s+(so\s+|that\s+|really\s+)?(angry|mad|annoyed|sad|upset|hurt|shy|embarrassed)\b|\b(gussa|naraz|naraaz|dukhi|udaas|udas)\s+(nahi|nhi)\b/g;

export function emoteFor(text: string): Emote {
  const t = text.toLowerCase().replace(DENIED, "");
  for (const [emote, re] of RULES) if (re.test(t)) return emote;
  return "happy";
}
