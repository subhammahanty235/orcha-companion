"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { api, ApiError, errorMessage, type StreamEvent } from "@/lib/api";
import type { Look, Message } from "@/types";

export type ChatMessage = Message & {
  /** Client-only: the optimistic user message before the server confirms it. */
  pending?: boolean;
  /** Client-only: the error shown on a failed reply. */
  errorText?: string;
  retryable?: boolean;
};

export type SendError = { code: string; message: string } | null;

const PAGE = 40;

function merge(current: ChatMessage[], incoming: Message[]): ChatMessage[] {
  const byId = new Map<number, ChatMessage>();
  for (const m of current) byId.set(m.id, m);
  for (const m of incoming) {
    const prev = byId.get(m.id);
    // Keep client-only fields; the server copy wins for content and status.
    byId.set(m.id, { ...prev, ...m, errorText: m.status === "failed" ? prev?.errorText : undefined });
  }
  return [...byId.values()].sort((a, b) => a.id - b.id);
}

export function useChat({
  onReplyingChange,
  onPaused,
  onUnprompted,
  onLook,
  onReply,
}: {
  onReplyingChange?: (v: boolean) => void;
  /** Called when she changes her look after a reply. */
  onLook?: (today: Look) => void;
  /** Called with her finished reply. */
  onReply?: (message: Message) => void;
  onPaused?: () => void;
  /** Called with messages she sent on her own (proactive or activity) that arrived by polling. */
  onUnprompted?: (messages: Message[]) => void;
} = {}) {
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [hasMore, setHasMore] = useState(false);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const [sending, setSending] = useState(false);
  const [sendError, setSendError] = useState<SendError>(null);
  const tempId = useRef(-1);
  const lastSeen = useRef(0);
  const onUnpromptedRef = useRef(onUnprompted);
  useEffect(() => {
    onUnpromptedRef.current = onUnprompted;
  }, [onUnprompted]);
  const sendingRef = useRef(false);

  useEffect(() => onReplyingChange?.(sending), [sending, onReplyingChange]);

  const syncLatest = useCallback(async () => {
    const r = await api.conversation.messages({ limit: PAGE });
    setMessages((cur) => merge(cur, r.messages));
    const newest = r.messages.at(-1)?.id ?? 0;
    if (lastSeen.current > 0) {
      // Messages she sent on her own, and late replies (occasion "late") to
      // a message whose reply failed earlier.
      const fresh = r.messages.filter(
        (m) =>
          m.id > lastSeen.current &&
          m.sender_type === "companion" &&
          (m.kind === "proactive" || m.kind === "activity" || (m.occasion as string | undefined) === "late"),
      );
      if (fresh.length) onUnpromptedRef.current?.(fresh);
    }
    lastSeen.current = Math.max(lastSeen.current, newest);
    return r;
  }, []);

  const loadInitial = useCallback(async () => {
    setLoading(true);
    setLoadError(null);
    try {
      const r = await syncLatest();
      setHasMore(r.has_more);
    } catch (e) {
      setLoadError(errorMessage(e));
    } finally {
      setLoading(false);
    }
  }, [syncLatest]);

  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect
    void loadInitial();
  }, [loadInitial]);

  // Pick up proactive messages and replies that finished while away. It
  // also runs in a background tab, so a message from her can notify.
  useEffect(() => {
    const tick = () => {
      if (!sendingRef.current) void syncLatest().catch(() => {});
    };
    const id = window.setInterval(tick, 30_000);
    window.addEventListener("focus", tick);
    return () => {
      window.clearInterval(id);
      window.removeEventListener("focus", tick);
    };
  }, [syncLatest]);

  const loadOlder = useCallback(async () => {
    if (loadingOlder || !hasMore) return;
    const first = messages.find((m) => m.id > 0);
    if (!first) return;
    setLoadingOlder(true);
    try {
      const r = await api.conversation.messages({ before: first.id, limit: PAGE });
      setMessages((cur) => merge(cur, r.messages));
      setHasMore(r.has_more);
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setLoadingOlder(false);
    }
  }, [hasMore, loadingOlder, messages]);

  const handleEvent = useCallback(
    (temp: number | null) => (e: StreamEvent) => {
      switch (e.event) {
        case "user_message":
          setMessages((cur) => merge(cur.filter((m) => m.id !== temp), [e.data.message]));
          break;
        case "reply_start":
          setMessages((cur) => merge(cur, [e.data.message]));
          break;
        case "reply_done":
          setMessages((cur) => merge(cur, [e.data.message]));
          onReply?.(e.data.message);
          break;
        case "delta":
          setMessages((cur) => cur.map((m) => (m.id === e.data.id ? { ...m, content: m.content + e.data.text } : m)));
          break;
        case "reply_deferred":
          setMessages((cur) => cur.filter((m) => m.id !== e.data.id));
          break;
        case "reply_error":
          setMessages((cur) =>
            merge(cur, [e.data.message]).map((m) =>
              m.id === e.data.message.id ? { ...m, errorText: e.data.error.message, retryable: e.data.error.retryable } : m,
            ),
          );
          break;
        case "system_message":
          setMessages((cur) => merge(cur, [e.data.message]));
          if (e.data.paused) onPaused?.();
          break;
        case "look":
          onLook?.(e.data.today);
          break;
        case "error":
          toast.error(e.data.error.message);
          break;
      }
    },
    [onPaused, onLook, onReply],
  );

  /** Sends a message. Returns false if it was not accepted (so the composer keeps the text). */
  const send = useCallback(
    async (content: string): Promise<boolean> => {
      const text = content.trim();
      if (!text || sendingRef.current) return false;
      sendingRef.current = true;
      setSending(true);
      setSendError(null);
      const temp = tempId.current--;
      const optimistic: ChatMessage = {
        id: temp,
        sender_type: "user",
        kind: "chat",
        content: text,
        status: "complete",
        created_at: new Date().toISOString(),
        pending: true,
      };
      setMessages((cur) => [...cur, optimistic]);
      try {
        await api.conversation.send(text, handleEvent(temp));
        return true;
      } catch (err) {
        setMessages((cur) => cur.filter((m) => m.id !== temp));
        const e = err instanceof ApiError ? err : null;
        setSendError({ code: e?.code ?? "error", message: errorMessage(err) });
        if (e?.code === "account_paused") onPaused?.();
        return false;
      } finally {
        sendingRef.current = false;
        setSending(false);
        // The stream may have been cut by the network; the server still saves the reply.
        void syncLatest().catch(() => {});
      }
    },
    [handleEvent, onPaused, syncLatest],
  );

  const retry = useCallback(
    async (id: number) => {
      if (sendingRef.current) return;
      sendingRef.current = true;
      setSending(true);
      setSendError(null);
      try {
        await api.conversation.retry(id, handleEvent(null));
      } catch (err) {
        toast.error(errorMessage(err));
      } finally {
        sendingRef.current = false;
        setSending(false);
        void syncLatest().catch(() => {});
      }
    },
    [handleEvent, syncLatest],
  );

  return { messages, hasMore, loading, loadError, loadingOlder, sending, sendError, setSendError, send, retry, loadOlder, reload: loadInitial };
}
