"use client";

import { useRouter } from "next/navigation";
import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { api, ApiError } from "@/lib/api";
import type { User } from "@/types";

type Status = "loading" | "authenticated" | "anonymous" | "error";

type SessionValue = {
  status: Status;
  user: User | null;
  hasCompanion: boolean;
  error: string | null;
  refresh: () => Promise<void>;
  setSession: (user: User, hasCompanion: boolean) => void;
  signOut: () => Promise<void>;
};

const SessionContext = createContext<SessionValue | null>(null);

export function SessionProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<Status>("loading");
  const [user, setUser] = useState<User | null>(null);
  const [hasCompanion, setHasCompanion] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const refresh = useCallback(async () => {
    try {
      const s = await api.auth.me();
      setUser(s.user);
      setHasCompanion(s.has_companion);
      setStatus("authenticated");
      setError(null);
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) {
        setUser(null);
        setStatus("anonymous");
      } else {
        setError(e instanceof ApiError ? e.message : "Can't reach the server.");
        setStatus("error");
      }
    }
  }, []);

  useEffect(() => {
    // Initial session check on mount.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    void refresh();
  }, [refresh]);

  const setSession = useCallback((u: User, has: boolean) => {
    setUser(u);
    setHasCompanion(has);
    setStatus("authenticated");
  }, []);

  const signOut = useCallback(async () => {
    try {
      await api.auth.logout();
    } finally {
      setUser(null);
      setHasCompanion(false);
      setStatus("anonymous");
    }
  }, []);

  const value = useMemo(
    () => ({ status, user, hasCompanion, error, refresh, setSession, signOut }),
    [status, user, hasCompanion, error, refresh, setSession, signOut],
  );
  return <SessionContext.Provider value={value}>{children}</SessionContext.Provider>;
}

export function useSession() {
  const ctx = useContext(SessionContext);
  if (!ctx) throw new Error("useSession must be used inside SessionProvider");
  return ctx;
}

/**
 * Client-side route guard. The API enforces auth on every request; this only
 * sends people to the right screen.
 *  - companion "required": signed in and onboarding done (the app)
 *  - companion "none": signed in and no companion yet (onboarding)
 *  - guest: only for signed-out users (login/register)
 */
export function useGuard(mode: "required" | "none" | "guest") {
  const s = useSession();
  const router = useRouter();
  let target: string | null = null;
  if (s.status === "anonymous" && mode !== "guest") target = "/login";
  if (s.status === "authenticated") {
    if (mode === "guest") target = s.hasCompanion ? "/app/chat" : "/onboarding";
    else if (mode === "required" && !s.hasCompanion) target = "/onboarding";
    else if (mode === "none" && s.hasCompanion) target = "/app/chat";
  }
  useEffect(() => {
    if (target) router.replace(target);
  }, [target, router]);
  const ready = target === null && (mode === "guest" ? s.status !== "loading" : s.status === "authenticated");
  return { ...s, ready };
}
