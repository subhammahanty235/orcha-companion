"use client";

import {
  Cake,
  CalendarCheck,
  Check,
  Coffee,
  Copy,
  Heart,
  MessageCircleHeart,
  Moon,
  MoonStar,
  RotateCcw,
  ShieldAlert,
  Shirt,
  Sparkles,
  Sun,
  TriangleAlert,
  type LucideIcon,
} from "lucide-react";
import { memo, useState, type ReactNode } from "react";
import { AvatarBadge } from "@/components/avatar/companion-avatar";
import type { ChatMessage } from "@/hooks/use-chat";
import { OCCASION_LABEL } from "@/lib/presence";
import { cn } from "@/lib/utils";
import type { Appearance, Occasion } from "@/types";

const OCCASION_ICON: Record<Occasion, LucideIcon> = {
  morning: Sun,
  birthday: Cake,
  follow_up: CalendarCheck,
  check_in: MessageCircleHeart,
  memory: Heart,
  break: Coffee,
  back: Sparkles,
  wind_down: Moon,
  goodnight: MoonStar,
  changed: Shirt,
};

/** A small contextual label above a message she sent unprompted. */
function OccasionLabel({ occasion, kind, name }: { occasion?: Occasion; kind: string; name: string }) {
  if (kind !== "proactive" && kind !== "activity") return null;
  const Icon = occasion ? OCCASION_ICON[occasion] : Sparkles;
  const label = occasion ? OCCASION_LABEL[occasion] : `${name} messaged you`;
  return (
    <p className={cn("mb-1 flex items-center gap-1 px-1 text-[11px]", kind === "activity" ? "text-muted-foreground" : "text-primary")}>
      <Icon className="size-3" /> {label}
    </p>
  );
}

export function formatTime(iso: string) {
  return new Date(iso).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
}

function CopyButton({ text }: { text: string }) {
  const [done, setDone] = useState(false);
  return (
    <button
      type="button"
      aria-label="Copy message"
      onClick={() => {
        void navigator.clipboard?.writeText(text).then(() => {
          setDone(true);
          setTimeout(() => setDone(false), 1500);
        });
      }}
      className="rounded-md p-1 text-muted-foreground opacity-0 transition-opacity group-hover/msg:opacity-100 hover:bg-muted hover:text-foreground focus-visible:opacity-100"
    >
      {done ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
    </button>
  );
}

export function TypingIndicator() {
  return (
    <span className="inline-flex items-center gap-1 py-1" aria-label="Typing">
      {[0, 1, 2].map((i) => (
        <span key={i} className="typing-dot size-1.5 rounded-full bg-foreground/70" style={{ animationDelay: `${i * 0.15}s` }} />
      ))}
    </span>
  );
}

/** Turns plain URLs/domains in safety text into links. */
function linkify(text: string): ReactNode[] {
  const parts = text.split(/(\b(?:https?:\/\/)?(?:[a-z0-9-]+\.)+(?:com|org|in|gov\.in)\b\S*)/gi);
  return parts.map((p, i) =>
    i % 2 === 1 ? (
      <a key={i} href={p.startsWith("http") ? p : `https://${p}`} target="_blank" rel="noreferrer" className="underline underline-offset-2">
        {p}
      </a>
    ) : (
      p
    ),
  );
}

type Props = {
  message: ChatMessage;
  companionName: string;
  appearance?: Appearance;
  showAvatar: boolean;
  canRetry: boolean;
  onRetry: (id: number) => void;
};

export const MessageItem = memo(function MessageItem({ message: m, companionName, appearance, showAvatar, canRetry, onRetry }: Props) {
  const time = formatTime(m.created_at);
  const full = new Date(m.created_at).toLocaleString();

  if (m.sender_type === "system") {
    return (
      <div className="mx-auto my-3 w-full max-w-lg rounded-sm border border-sky-400/25 bg-sky-400/[0.07] p-4 text-sm" role="note">
        <p className="mb-2 flex items-center gap-2 text-xs font-medium text-sky-800 dark:text-sky-200">
          <ShieldAlert className="size-4" /> {m.kind === "safety" ? "A message from the app" : "Notice"}
        </p>
        <p className="leading-relaxed whitespace-pre-line text-foreground/90">{linkify(m.content)}</p>
        <p className="mt-2 text-[11px] text-muted-foreground" title={full}>{time}</p>
      </div>
    );
  }

  if (m.sender_type === "user") {
    return (
      <div className="group/msg flex justify-end gap-2 pl-10">
        <div className="flex flex-col items-end">
          <div className="flex items-center gap-1">
            <CopyButton text={m.content} />
            <div
              className={cn(
                "max-w-[min(34rem,100%)] rounded-2xl rounded-br-md bg-primary px-3.5 py-2 text-[17px] leading-relaxed break-words whitespace-pre-wrap text-primary-foreground",
                m.pending && "opacity-70",
              )}
            >
              {m.content}
            </div>
          </div>
          <p className="mt-1 px-1 text-[11px] text-muted-foreground" title={full}>
            {m.pending ? "Sending…" : time}
          </p>
        </div>
      </div>
    );
  }

  // Companion: one message may hold several bubbles separated by newlines,
  // the way people send several short texts.
  const bubbles = m.content.split(/\n+/).map((b) => b.trim()).filter(Boolean);
  const streaming = m.status === "streaming";
  const failed = m.status === "failed";
  return (
    <div className="group/msg flex gap-2.5 pr-10">
      <div className="w-8 shrink-0 self-end pb-5">
        {showAvatar && <AvatarBadge appearance={appearance} name={companionName} size={32} />}
      </div>
      <div className="flex min-w-0 flex-col items-start">
        <OccasionLabel occasion={m.occasion} kind={m.kind} name={companionName} />
        {failed ? (
          <div className="flex max-w-md items-start gap-2.5 rounded-2xl rounded-bl-md border border-destructive/30 bg-destructive/10 px-3.5 py-2.5 text-sm">
            <TriangleAlert className="mt-0.5 size-4 shrink-0 text-destructive" />
            <div>
              <p>{m.errorText ?? "She couldn't reply to this message."}</p>
              {canRetry && m.retryable !== false && (
                <button type="button" onClick={() => onRetry(m.id)} className="mt-1.5 inline-flex items-center gap-1.5 text-xs font-medium text-foreground hover:underline">
                  <RotateCcw className="size-3" /> Try again
                </button>
              )}
            </div>
          </div>
        ) : (
          <div className="flex flex-col items-start gap-1">
            {streaming && bubbles.length === 0 ? (
              <div className="rounded-2xl rounded-bl-md bg-muted px-3.5 py-2.5">
                <TypingIndicator />
              </div>
            ) : (
              bubbles.map((b, i) => (
                <div key={i} className="flex items-center gap-1">
                  <div
                    className={cn(
                      "max-w-[min(34rem,100%)] rounded-2xl bg-muted px-3.5 py-2 text-[17px] leading-relaxed break-words whitespace-pre-wrap ring-1 ring-border animate-in fade-in-0 slide-in-from-bottom-1 duration-300",
                      i === bubbles.length - 1 && "rounded-bl-md",
                    )}
                  >
                    {b}
                    {streaming && i === bubbles.length - 1 && <span className="ml-0.5 inline-block h-4 w-[2px] translate-y-0.5 animate-pulse bg-primary" />}
                  </div>
                  {!streaming && i === bubbles.length - 1 && <CopyButton text={m.content} />}
                </div>
              ))
            )}
          </div>
        )}
        <p className="mt-1 px-1 text-[11px] text-muted-foreground" title={full}>{streaming ? "Typing…" : time}</p>
      </div>
    </div>
  );
});
