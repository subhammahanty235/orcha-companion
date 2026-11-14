import type {
  AIStatus,
  Availability,
  DailyRhythm,
  Appearance,
  Billing,
  Companion,
  Look,
  Identity,
  Memory,
  Message,
  Moment,
  Personality,
  Relationship,
  RhythmPreset,
  RhythmPreviewItem,
  Settings,
  User,
} from "@/types";

/** An error returned by the API, with a stable code. */
export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    public fields?: Record<string, string>,
  ) {
    super(message);
  }
}

async function parseError(res: Response): Promise<ApiError> {
  try {
    const body = await res.json();
    const e = body?.error ?? {};
    return new ApiError(res.status, e.code ?? "error", e.message ?? res.statusText, e.fields);
  } catch {
    if (res.status === 502 || res.status === 503 || res.status === 504) {
      return new ApiError(res.status, "backend_unreachable", "Can't reach the server. Is the backend running?");
    }
    return new ApiError(res.status, "error", res.statusText || "Request failed");
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response;
  try {
    res = await fetch(`/api${path}`, {
      method,
      credentials: "same-origin",
      headers: body !== undefined ? { "Content-Type": "application/json" } : undefined,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  } catch {
    throw new ApiError(0, "network", "Network error. Check your connection.");
  }
  if (!res.ok) throw await parseError(res);
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

export type StreamEvent =
  | { event: "user_message"; data: { message: Message } }
  | { event: "reply_start"; data: { message: Message } }
  | { event: "delta"; data: { id: number; text: string } }
  | { event: "reply_done"; data: { message: Message } }
  | { event: "reply_error"; data: { message: Message; error: { code: string; message: string; retryable: boolean } } }
  /** The reply failed for now; she answers later (it arrives by polling). */
  | { event: "reply_deferred"; data: { id: number } }
  | { event: "system_message"; data: { message: Message; paused: boolean } }
  /** She changed her look after the reply (feeling good: her mood look). */
  | { event: "look"; data: { today: Look } }
  | { event: "error"; data: { error: { code: string; message: string } } };

/**
 * POSTs and reads a Server-Sent Events response. EventSource only supports
 * GET, so the stream is parsed by hand.
 */
async function stream(path: string, body: unknown, onEvent: (e: StreamEvent) => void, signal?: AbortSignal) {
  let res: Response;
  try {
    res = await fetch(`/api${path}`, {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json", Accept: "text/event-stream" },
      body: JSON.stringify(body),
      signal,
    });
  } catch (e) {
    if ((e as Error).name === "AbortError") return;
    throw new ApiError(0, "network", "Network error. Check your connection.");
  }
  if (!res.ok) throw await parseError(res);
  if (!res.body) throw new ApiError(0, "network", "Streaming is not supported by this browser.");
  const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
  let buf = "";
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buf += value;
    let idx: number;
    while ((idx = buf.indexOf("\n\n")) >= 0) {
      const chunk = buf.slice(0, idx);
      buf = buf.slice(idx + 2);
      let event = "message";
      const data: string[] = [];
      for (const line of chunk.split("\n")) {
        if (line.startsWith("event:")) event = line.slice(6).trim();
        else if (line.startsWith("data:")) data.push(line.slice(5).trimStart());
      }
      if (data.length === 0) continue; // comment / ping
      try {
        onEvent({ event, data: JSON.parse(data.join("\n")) } as StreamEvent);
      } catch {
        // ignore malformed events
      }
    }
  }
}

export type RegisterInput = {
  email: string;
  password: string;
  display_name: string;
  date_of_birth: string;
  confirm_adult: boolean;
  accept_terms: boolean;
  timezone: string;
  signup_code: string;
};

export type CreateCompanionInput = Identity & {
  personality: Personality;
  appearance: Appearance;
  relationship: Relationship;
  /** The optional "How should she spend her day?" step. */
  daily_rhythm: RhythmPreset;
};

export type RhythmPatch = Partial<Pick<DailyRhythm, "adaptive" | "routine" | "proactive" | "quiet_hours">>;

/** Companion endpoints also send what she wears today; it travels on the companion. */
type CompanionResponse = { companion: Companion; today?: Look };
const withToday = (r: CompanionResponse): Companion => ({ ...r.companion, today: r.today });

type Session = { user: User; has_companion: boolean };

export type MemoryInput = {
  memory_type: string;
  content: string;
  importance?: number;
  event_date?: string | null;
  recurrence?: "none" | "yearly";
};

export const api = {
  auth: {
    me: () => request<Session>("GET", "/auth/me"),
    register: (input: RegisterInput) => request<Session>("POST", "/auth/register", input),
    login: (email: string, password: string) => request<Session>("POST", "/auth/login", { email, password }),
    logout: () => request<void>("POST", "/auth/logout"),
    forgot: (email: string) => request<{ status: string }>("POST", "/auth/forgot-password", { email }),
    reset: (token: string, password: string) => request<void>("POST", "/auth/reset-password", { token, password }),
  },
  companion: {
    get: () => request<CompanionResponse>("GET", "/companion").then(withToday),
    create: (input: CreateCompanionInput) => request<CompanionResponse>("POST", "/companion", input).then(withToday),
    updateIdentity: (input: Identity) => request<CompanionResponse>("PATCH", "/companion", input).then(withToday),
    updateAppearance: (a: Appearance) => request<CompanionResponse>("PATCH", "/companion/appearance", a).then(withToday),
    /** She wears her saved outfit right away, for the rest of her day. */
    resetLook: () => request<CompanionResponse>("DELETE", "/companion/look").then(withToday),
    updatePersonality: (p: Personality) => request<CompanionResponse>("PATCH", "/companion/personality", p).then(withToday),
    updateRelationship: (r: Relationship) => request<CompanionResponse>("PATCH", "/companion/preferences", r).then(withToday),
  },

  conversation: {
    get: () =>
      request<{ conversation: { id: string; created_at: string }; message_count: number; ai: AIStatus }>(
        "GET",
        "/conversation",
      ),
    messages: (q: { before?: number; after?: number; limit?: number } = {}) => {
      const p = new URLSearchParams();
      if (q.before) p.set("before", String(q.before));
      if (q.after) p.set("after", String(q.after));
      if (q.limit) p.set("limit", String(q.limit));
      return request<{ messages: Message[]; has_more: boolean }>("GET", `/conversation/messages?${p}`);
    },
    send: (content: string, onEvent: (e: StreamEvent) => void, signal?: AbortSignal) =>
      stream("/conversation/messages/stream", { content }, onEvent, signal),
    retry: (id: number, onEvent: (e: StreamEvent) => void, signal?: AbortSignal) =>
      stream(`/conversation/messages/${id}/retry`, {}, onEvent, signal),
    clear: () => request<void>("DELETE", "/conversation/messages"),
  },
  memories: {
    list: () => request<{ memories: Memory[]; semantic_search: boolean }>("GET", "/memories"),
    create: (m: MemoryInput) => request<{ memory: Memory }>("POST", "/memories", m).then((r) => r.memory),
    update: (id: string, m: MemoryInput) =>
      request<{ memory: Memory }>("PATCH", `/memories/${id}`, m).then((r) => r.memory),
    remove: (id: string) => request<void>("DELETE", `/memories/${id}`),
    clear: () => request<{ deleted: number }>("DELETE", "/memories"),
  },
  moments: {
    list: () => request<{ moments: Moment[] }>("GET", "/moments").then((r) => r.moments),
  },
  availability: {
    /** Her availability, and the model's status (online or not) with it. */
    get: () => request<{ availability: Availability; ai?: AIStatus }>("GET", "/companion/availability"),
    /** state: "available" brings her back, "sleeping" lets her rest, "" clears; paused pauses adaptive behaviour until morning. */
    update: (p: { state?: "" | "available" | "away" | "sleeping"; paused?: boolean }) =>
      request<{ availability: Availability }>("PATCH", "/companion/availability/preferences", p).then((r) => r.availability),
  },
  rhythm: {
    get: () => request<{ daily_rhythm: DailyRhythm }>("GET", "/companion/daily-rhythm").then((r) => r.daily_rhythm),
    update: (p: RhythmPatch) =>
      request<{ daily_rhythm: DailyRhythm }>("PATCH", "/companion/daily-rhythm", p).then((r) => r.daily_rhythm),
    preview: () =>
      request<{ preview: { adaptive: boolean; items: RhythmPreviewItem[] } }>("GET", "/companion/daily-rhythm/preview").then((r) => r.preview),
    resetLearning: () =>
      request<{ daily_rhythm: DailyRhythm }>("POST", "/companion/daily-rhythm/reset-learning").then((r) => r.daily_rhythm),
    clearActivity: () =>
      request<{ daily_rhythm: DailyRhythm }>("DELETE", "/companion/daily-rhythm/activity").then((r) => r.daily_rhythm),
  },
  settings: {
    get: () => request<{ settings: Settings }>("GET", "/settings").then((r) => r.settings),
    update: (s: Partial<Pick<Settings, "display_name" | "timezone" | "training_consent">>) =>
      request<{ settings: Settings }>("PATCH", "/settings", s).then((r) => r.settings),
    deleteAccount: (password: string) => request<void>("DELETE", "/account", { password }),
  },
  billing: {
    get: () => request<Billing>("GET", "/billing"),
    checkout: () => request<{ url: string }>("POST", "/billing/checkout"),
  },
};

/** A readable message for any thrown value. */
export function errorMessage(e: unknown): string {
  if (e instanceof ApiError) return e.message;
  return "Something went wrong. Please try again.";
}
