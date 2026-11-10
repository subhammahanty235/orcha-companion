/** Parses "YYYY-MM-DD" as a local calendar day (no time-zone shift). */
export function parseDay(s: string): Date {
  const [y, m, d] = s.split("-").map(Number);
  return new Date(y, m - 1, d);
}

/** "3 Mar · every year" or "Fri 13 Nov 2026". */
export function formatEventDate(date: string, yearly: boolean): string {
  const d = parseDay(date);
  return yearly
    ? `${d.toLocaleDateString([], { day: "numeric", month: "short" })} · every year`
    : d.toLocaleDateString([], { weekday: "short", day: "numeric", month: "short", year: "numeric" });
}

/** "Today", "Tomorrow", "In 5 days", "In 3 weeks", "Yesterday", "2 days ago". */
export function relativeDay(days: number): string {
  if (days === 0) return "Today";
  if (days === 1) return "Tomorrow";
  if (days === -1) return "Yesterday";
  if (days < 0) return `${-days} days ago`;
  if (days < 14) return `In ${days} days`;
  return `In ${Math.round(days / 7)} weeks`;
}
