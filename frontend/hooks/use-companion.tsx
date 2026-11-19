"use client";

import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import type { Emote } from "@/components/avatar/avatar-model";
import { api, errorMessage } from "@/lib/api";
import { emoteFor } from "@/lib/emote";
import { presenceCopy } from "@/lib/presence";
import type { AIStatus, Availability, Companion } from "@/types";

/** What the small status dot shows. */
export type BadgeStatus = "online" | "busy" | "away" | "resting" | "sleeping" | "offline";

type CompanionValue = {
  companion: Companion | null;
  ai: AIStatus | null;
  /** The model is configured but can't be reached right now. */
  offline: boolean;
  error: string | null;
  setCompanion: (c: Companion) => void;
  reload: () => Promise<void>;
  /** True while she is replying; drives the availability indicator. */
  replying: boolean;
  setReplying: (v: boolean) => void;
  /** Dot colour for avatar badges. */
  availability: BadgeStatus;
  availabilityLabel: string;
  /** Her simulated state, as decided by the backend (null until loaded). */
  presence: Availability | null;
  /** She is asleep (her avatar shows it, and with surprise looks she sleeps in a bedsheet). */
  asleep: boolean;
  setPresence: (a: Availability) => void;
  refreshPresence: () => Promise<void>;
  /** Her emote for the message she just sent; `at` makes each one play, even the same emote twice. */
  emote: { kind: Emote; at: number } | null;
  /** Shows the emote that fits a message she sent (lib/emote.ts). */
  reactTo: (text: string) => void;
};

const Ctx = createContext<CompanionValue | null>(null);

export function CompanionProvider({ children }: { children: ReactNode }) {
  const [companion, setCompanion] = useState<Companion | null>(null);
  const [ai, setAI] = useState<AIStatus | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [replying, setReplying] = useState(false);
  const [presence, setPresence] = useState<Availability | null>(null);
  const [emote, setEmote] = useState<CompanionValue["emote"]>(null);
  const reactTo = useCallback((text: string) => setEmote({ kind: emoteFor(text), at: Date.now() }), []);
  const wasReplying = useRef(false);

  const reload = useCallback(async () => {
    try {
      const [c, conv] = await Promise.all([api.companion.get(), api.conversation.get()]);
      setCompanion(c);
      setAI(conv.ai);
      setError(null);
    } catch (e) {
      setError(errorMessage(e));
    }
  }, []);

  useEffect(() => {
    // Load the companion once for the whole app shell.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    void reload();
  }, [reload]);

  const refreshPresence = useCallback(async () => {
    try {
      const r = await api.availability.get();
      setPresence(r.availability);
      if (r.ai) setAI(r.ai);
    } catch {
      // Keep the last known state; the next poll tries again.
    }
  }, []);

  // The backend decides transitions; poll it, and check right away when the
  // tab comes back or a reply finishes (chatting can bend her routine).
  useEffect(() => {
    if (!companion) return;
    // Fetches from the backend; state is set when the response arrives.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    void refreshPresence();
    const tick = () => document.visibilityState === "visible" && void refreshPresence();
    // Check more often while she is offline, so she comes back quickly.
    const id = window.setInterval(tick, ai?.online === false ? 15_000 : 60_000);
    window.addEventListener("focus", tick);
    return () => {
      window.clearInterval(id);
      window.removeEventListener("focus", tick);
    };
  }, [companion, refreshPresence, ai?.online]);
  useEffect(() => {
    if (wasReplying.current && !replying) void refreshPresence();
    wasReplying.current = replying;
  }, [replying, refreshPresence]);
  // Back from getting changed: load her new look.
  const changing = presence?.kind === "changing";
  const wasChanging = useRef(false);
  useEffect(() => {
    if (wasChanging.current && !changing) void reload();
    wasChanging.current = changing;
  }, [changing, reload]);

  // Her look can change during the day (her morning shower): fetch it again then.
  const lookUntil = companion?.today?.until;
  useEffect(() => {
    if (!lookUntil) return;
    // A little after the change, and at most a day away (setTimeout overflows past ~24 days).
    const ms = Math.min(Date.parse(lookUntil) - Date.now() + 2_000, 86_400_000);
    if (Number.isNaN(ms)) return;
    const id = window.setTimeout(() => void reload(), Math.max(ms, 1_000));
    return () => window.clearTimeout(id);
  }, [lookUntil, reload]);

  const value = useMemo<CompanionValue>(() => {
    const state = presence?.state ?? "available";
    const offline = !!ai?.configured && ai.online === false;
    const availability: BadgeStatus = !ai?.configured || offline
      ? "offline"
      : replying
        ? "online"
        : state === "available"
          ? "online"
          : state === "busy" || state === "away"
            ? "away"
            : state;
    const availabilityLabel = !ai?.configured ? "Not connected" : offline ? "Offline" : replying ? "Typing…" : presenceCopy(presence).label;
    return {
      companion, ai, offline, error, setCompanion, reload, replying, setReplying, availability, availabilityLabel,
      presence, setPresence, refreshPresence, asleep: state === "sleeping", emote, reactTo,
    };
  }, [companion, ai, error, reload, replying, presence, refreshPresence, emote, reactTo]);

  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function useCompanion() {
  const ctx = useContext(Ctx);
  if (!ctx) throw new Error("useCompanion must be used inside CompanionProvider");
  return ctx;
}


/** Like useCompanion, but returns null outside the app shell (e.g. onboarding, landing). */
export function useCompanionMaybe() {
  return useContext(Ctx);
}
