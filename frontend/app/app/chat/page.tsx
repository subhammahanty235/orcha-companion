"use client";

import { ArrowDown, PanelRight, PlugZap, RefreshCw } from "lucide-react";
import { Fragment, useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { CompanionPanel } from "@/components/app-shell/companion-panel";
import { AvatarBadge } from "@/components/avatar/companion-avatar";
import { Composer, type ComposerHandle } from "@/components/chat/composer";
import { MessageItem } from "@/components/chat/message-item";
import { StatusIndicator } from "@/components/rhythm/status-indicator";
import { Button } from "@/components/ui/button";
import { Sheet, SheetContent, SheetTitle } from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { Spinner } from "@/components/ui-ext/field";
import { useChat, type ChatMessage } from "@/hooks/use-chat";
import { useCompanion } from "@/hooks/use-companion";
import { useSession } from "@/hooks/use-session";
import { notify } from "@/lib/notify";
import type { Look, Message } from "@/types";
import { todaysAppearance } from "@/lib/look";

function dayLabel(iso: string) {
  const d = new Date(iso);
  const today = new Date();
  const yesterday = new Date();
  yesterday.setDate(today.getDate() - 1);
  if (d.toDateString() === today.toDateString()) return "Today";
  if (d.toDateString() === yesterday.toDateString()) return "Yesterday";
  return d.toLocaleDateString([], { weekday: "long", month: "long", day: "numeric", year: d.getFullYear() === today.getFullYear() ? undefined : "numeric" });
}

const STARTERS = ["Hey! How's your day going?", "Tell me something about you I don't know yet.", "I had the weirdest day…"];

export default function ChatPage() {
  const { companion, setCompanion, ai, availability, setReplying, presence, refreshPresence, asleep, reactTo } = useCompanion();
  const { user, refresh } = useSession();
  const onUnprompted = useCallback(
    (msgs: Message[]) => {
      void refreshPresence();
      // Her avatar reacts to what she says on her own too.
      if (msgs.length) reactTo(msgs[msgs.length - 1].content);
      // Quiet hours can silence notifications; the message is in the chat either way.
      if (document.visibilityState === "visible" || (presence?.quiet_now && presence.suppress_notifications)) return;
      const m = msgs[msgs.length - 1];
      notify(companion?.name ?? "New message", m.content);
    },
    [companion?.name, presence, refreshPresence, reactTo],
  );
  const onReply = useCallback((m: Message) => reactTo(m.content), [reactTo]);
  const onLook = useCallback((today: Look) => companion && setCompanion({ ...companion, today }), [companion, setCompanion]);
  const chat = useChat({ onReplyingChange: setReplying, onPaused: refresh, onUnprompted, onLook, onReply });
  const scroller = useRef<HTMLDivElement>(null);
  const topSentinel = useRef<HTMLDivElement>(null);
  const composer = useRef<ComposerHandle>(null);
  const [atBottom, setAtBottom] = useState(true);
  const [panelOpen, setPanelOpen] = useState(false);
  const prevHeight = useRef(0);
  const prevFirstId = useRef<number | null>(null);

  const name = companion?.name ?? "her";
  const paused = !!user?.age_flagged_at;
  const notConfigured = ai !== null && !ai.configured;

  const scrollToBottom = useCallback((smooth = false) => {
    const el = scroller.current;
    if (el) el.scrollTo({ top: el.scrollHeight, behavior: smooth ? "smooth" : "auto" });
  }, []);

  // Keep the view pinned to the bottom while near it; keep position when older messages load.
  useLayoutEffect(() => {
    const el = scroller.current;
    if (!el) return;
    const firstId = chat.messages[0]?.id ?? null;
    if (prevFirstId.current !== null && firstId !== null && firstId < prevFirstId.current) {
      el.scrollTop += el.scrollHeight - prevHeight.current;
    } else if (atBottom) {
      el.scrollTop = el.scrollHeight;
    }
    prevFirstId.current = firstId;
    prevHeight.current = el.scrollHeight;
  }, [chat.messages, atBottom]);

  // Load older messages when the top comes into view.
  useEffect(() => {
    const el = topSentinel.current;
    if (!el) return;
    const io = new IntersectionObserver((entries) => {
      if (entries[0]?.isIntersecting) void chat.loadOlder();
    }, { root: scroller.current, rootMargin: "200px 0px 0px 0px" });
    io.observe(el);
    return () => io.disconnect();
  }, [chat.loadOlder]); // eslint-disable-line react-hooks/exhaustive-deps

  // With cacheComponents this page stays mounted when hidden; close the sheet then.
  useLayoutEffect(() => () => setPanelOpen(false), []);

  const send = async (text: string) => {
    setAtBottom(true);
    requestAnimationFrame(() => scrollToBottom(true));
    return chat.send(text);
  };

  const lastFailedId = [...chat.messages].reverse().find((m) => m.sender_type === "companion")?.id;

  return (
    <div className="flex h-full flex-col">
      <header className="flex h-16 shrink-0 items-center justify-between gap-3 border-b border-border px-4 md:px-6">
        <div className="flex min-w-0 items-center gap-3">
          {companion ? (
            <AvatarBadge appearance={todaysAppearance(companion, asleep)} name={name} size={36} status={availability} />
          ) : (
            <Skeleton className="size-9 rounded-full" />
          )}
          <div className="min-w-0">
            {companion ? <h1 className="truncate font-medium">{companion.name}</h1> : <Skeleton className="h-4 w-24" />}
            <StatusIndicator />
          </div>
        </div>
        <Button variant="ghost" size="sm" className="xl:hidden" onClick={() => setPanelOpen(true)}>
          <PanelRight /> View {name}
        </Button>
      </header>

      {notConfigured && (
        <div role="alert" className="mx-4 mt-4 flex gap-3 rounded-sm border border-amber-500/30 bg-amber-500/10 p-4 text-sm md:mx-6">
          <PlugZap className="mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-300" />
          <div>
            <p className="font-medium text-amber-900 dark:text-amber-100">The AI model isn&apos;t connected yet</p>
            <p className="mt-1 text-amber-900/80 dark:text-amber-100/80">
              The server has no model configured, so {name} can&apos;t reply. Set <code className="rounded bg-foreground/5 px-1">AI_PROVIDER</code> and
              related variables on the backend (see the README), then restart it. Your conversation history is safe.
            </p>
          </div>
        </div>
      )}

      <div
        ref={scroller}
        onScroll={(e) => {
          const el = e.currentTarget;
          setAtBottom(el.scrollHeight - el.scrollTop - el.clientHeight < 80);
        }}
        className="relative min-h-0 flex-1 overflow-y-auto scrollbar-thin"
        role="log"
        aria-label={`Conversation with ${name}`}
        aria-live="polite"
        aria-relevant="additions"
      >
        <div className="mx-auto flex w-full max-w-3xl flex-col gap-3 px-4 py-6 md:px-6">
          <div ref={topSentinel} />
          {chat.loadingOlder && (
            <div className="flex justify-center py-2 text-muted-foreground"><Spinner /></div>
          )}
          {!chat.hasMore && !chat.loading && chat.messages.length > 0 && (
            <p className="py-4 text-center text-xs text-muted-foreground">This is where your story with {name} began.</p>
          )}

          {chat.loading ? (
            <div className="grid gap-4" aria-label="Loading messages">
              {[60, 40, 72, 52, 36].map((w, i) => (
                <div key={i} className={i % 2 ? "flex justify-end" : "flex gap-2.5"}>
                  {i % 2 === 0 && <Skeleton className="size-8 rounded-full" />}
                  <Skeleton className="h-10 rounded-2xl" style={{ width: `${w}%` }} />
                </div>
              ))}
            </div>
          ) : chat.loadError ? (
            <div className="grid place-items-center gap-3 py-20 text-center">
              <p className="text-sm text-muted-foreground">Couldn&apos;t load your conversation: {chat.loadError}</p>
              <Button variant="outline" size="sm" onClick={() => void chat.reload()}><RefreshCw /> Try again</Button>
            </div>
          ) : chat.messages.length === 0 ? (
            <div className="flex flex-col items-center py-16 text-center">
              {companion && <AvatarBadge appearance={todaysAppearance(companion, asleep)} name={name} size={72} />}
              <h2 className="mt-5 font-display text-3xl">Say hi to {name}</h2>
              <p className="mt-2 max-w-sm text-sm text-muted-foreground">
                This is the start of one long conversation. It never resets, and she&apos;ll remember what matters.
              </p>
              <div className="mt-6 flex flex-wrap justify-center gap-2">
                {STARTERS.map((s) => (
                  <button
                    key={s}
                    type="button"
                    onClick={() => composer.current?.setText(s)}
                    className="rounded-full border border-border px-3.5 py-1.5 text-sm text-muted-foreground transition-colors hover:border-foreground/25 hover:text-foreground"
                  >
                    {s}
                  </button>
                ))}
              </div>
            </div>
          ) : (
            chat.messages.map((m: ChatMessage, i) => {
              const prev = chat.messages[i - 1];
              const next = chat.messages[i + 1];
              const newDay = !prev || new Date(prev.created_at).toDateString() !== new Date(m.created_at).toDateString();
              const showAvatar = !next || next.sender_type !== "companion";
              return (
                <Fragment key={m.id}>
                  {newDay && (
                    <div className="my-2 flex items-center gap-3 text-[11px] text-muted-foreground">
                      <span className="h-px flex-1 bg-border" />
                      {dayLabel(m.created_at)}
                      <span className="h-px flex-1 bg-border" />
                    </div>
                  )}
                  <MessageItem
                    message={m}
                    companionName={name}
                    appearance={companion ? todaysAppearance(companion, asleep) : undefined}
                    showAvatar={showAvatar}
                    canRetry={m.id === lastFailedId && !chat.sending}
                    onRetry={(id) => void chat.retry(id)}
                  />
                </Fragment>
              );
            })
          )}
        </div>
        {!atBottom && (
          <Button
            variant="secondary"
            size="sm"
            className="sticky bottom-4 left-1/2 -translate-x-1/2 rounded-full shadow-lg"
            onClick={() => scrollToBottom(true)}
          >
            <ArrowDown /> Latest
          </Button>
        )}
      </div>

      <div className="shrink-0 px-4 pt-2 pb-4 md:px-6">
        <div className="mx-auto w-full max-w-3xl">
          {chat.sendError && (
            <div role="alert" className="mb-2 flex items-center justify-between gap-3 rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm">
              <span>{chat.sendError.message}</span>
              <button type="button" className="text-xs text-muted-foreground hover:text-foreground" onClick={() => chat.setSendError(null)}>Dismiss</button>
            </div>
          )}
          <Composer
            ref={composer}
            onSend={send}
            busy={chat.sending}
            disabled={paused || notConfigured || chat.loading}
            placeholder={paused ? "Chat is paused" : notConfigured ? "Waiting for the AI to be connected…" : `Message ${name}…`}
          />
          <p className="mt-2 text-center text-[11px] text-muted-foreground">
            {name} is an AI companion. Enter to send · Shift+Enter for a new line
          </p>
        </div>
      </div>

      <Sheet open={panelOpen} onOpenChange={setPanelOpen}>
        <SheetContent side="right" className="w-full overflow-y-auto p-0 sm:max-w-md">
          <SheetTitle className="sr-only">{name}</SheetTitle>
          <CompanionPanel />
        </SheetContent>
      </Sheet>
    </div>
  );
}
