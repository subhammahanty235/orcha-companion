"use client";

import { ArrowRight, Brain, MessageCircleHeart, Palette, Sparkles } from "lucide-react";
import Link from "next/link";
import { useEffect, useState } from "react";
import { CompanionAvatar } from "@/components/avatar/companion-avatar";
import { buttonVariants } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Page } from "@/components/ui-ext/page";
import { useCompanion } from "@/hooks/use-companion";
import { useSession } from "@/hooks/use-session";
import { api } from "@/lib/api";
import { MEMORY_TYPES } from "@/lib/options";
import { cn } from "@/lib/utils";
import type { Memory, Message } from "@/types";
import { todaysAppearance } from "@/lib/look";

function greeting() {
  const h = new Date().getHours();
  return h < 5 ? "Up late" : h < 12 ? "Good morning" : h < 18 ? "Good afternoon" : "Good evening";
}

export default function HomePage() {
  const { companion, offline, asleep } = useCompanion();
  const { user } = useSession();
  const [last, setLast] = useState<Message | null | undefined>(undefined);
  const [count, setCount] = useState<number | null>(null);
  const [memories, setMemories] = useState<Memory[] | null>(null);

  useEffect(() => {
    api.conversation.messages({ limit: 1 }).then((r) => setLast(r.messages[0] ?? null)).catch(() => setLast(null));
    api.conversation.get().then((r) => setCount(r.message_count)).catch(() => {});
    api.memories.list().then((r) => setMemories(r.memories)).catch(() => setMemories([]));
  }, []);

  const name = companion?.name ?? "";
  return (
    <Page className="max-w-5xl">
      <p className="text-sm text-muted-foreground">{greeting()}{user?.display_name ? `, ${user.display_name}` : ""}</p>
      <h1 className="mt-1 font-display text-4xl md:text-5xl">{name ? (offline ? `${name} is offline right now.` : `${name} is here for you.`) : <Skeleton className="h-12 w-80" />}</h1>

      <div className="mt-8 grid gap-4 md:grid-cols-[1.4fr_1fr]">
        <Link href="/app/chat" className="surface group relative flex flex-col justify-between overflow-hidden p-6 transition-colors hover:border-foreground/20">
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <MessageCircleHeart className="size-4 text-primary" /> Your conversation
            {count !== null && <span>· {count} message{count === 1 ? "" : "s"}</span>}
          </div>
          <div className="mt-6 min-h-16">
            {last === undefined ? (
              <Skeleton className="h-5 w-3/4" />
            ) : last ? (
              <>
                <p className="text-xs text-muted-foreground">{last.sender_type === "user" ? "You" : last.sender_type === "companion" ? name : "App"} · {new Date(last.created_at).toLocaleString([], { dateStyle: "medium", timeStyle: "short" })}</p>
                <p className="mt-1 line-clamp-2 text-lg">{last.content || (last.status === "failed" ? "A reply didn't go through." : "…")}</p>
              </>
            ) : (
              <p className="text-lg text-muted-foreground">You haven&apos;t talked yet. Say hi.</p>
            )}
          </div>
          <span className="mt-6 inline-flex items-center gap-1.5 text-sm text-primary">
            Continue the conversation <ArrowRight className="size-4 transition-transform group-hover:translate-x-0.5" />
          </span>
        </Link>
        <div className="surface relative h-72 overflow-hidden md:h-auto xl:hidden">
          {companion ? <CompanionAvatar appearance={todaysAppearance(companion, asleep)} framing="portrait" live /> : <Skeleton className="h-full w-full" />}
        </div>
        <div className="surface hidden flex-col justify-between p-6 xl:flex">
          <Sparkles className="size-5 text-primary" />
          <div>
            <p className="font-medium">Make her more yours</p>
            <p className="mt-1 text-sm text-muted-foreground">Adjust her look, personality and how she talks to you at any time.</p>
          </div>
          <Link href="/app/personalise" className={cn(buttonVariants({ variant: "outline" }), "self-start")}>
            <Palette /> Personalise
          </Link>
        </div>
      </div>

      <section className="mt-10">
        <div className="flex items-end justify-between">
          <h2 className="flex items-center gap-2 font-medium"><Brain className="size-4 text-primary" /> What {name || "she"} remembers</h2>
          <Link href="/app/memories" className="text-sm text-muted-foreground hover:text-foreground">See all</Link>
        </div>
        <div className="mt-4 grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {memories === null ? (
            Array.from({ length: 3 }, (_, i) => <Skeleton key={i} className="h-24 rounded-2xl" />)
          ) : memories.length === 0 ? (
            <p className="surface col-span-full p-6 text-sm text-muted-foreground">
              Nothing yet. As you talk, {name || "she"} will remember the things that matter, and they&apos;ll show up here for you to review.
            </p>
          ) : (
            memories.slice(0, 6).map((m) => (
              <div key={m.id} className="surface p-4">
                <p className="text-[11px] tracking-wide text-muted-foreground uppercase">{MEMORY_TYPES.find((t) => t.value === m.memory_type)?.label}</p>
                <p className="mt-1.5 text-sm leading-relaxed">{m.content}</p>
              </div>
            ))
          )}
        </div>
      </section>
    </Page>
  );
}
