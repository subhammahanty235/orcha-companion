"use client";

import { CalendarDays, Cake, Heart, Repeat } from "lucide-react";
import Link from "next/link";
import { useEffect, useRef, useState } from "react";
import { useCompanion } from "@/hooks/use-companion";
import { api } from "@/lib/api";
import { relativeDay } from "@/lib/dates";
import { cn } from "@/lib/utils";
import type { Moment } from "@/types";

const ICON = { birthday: Cake, anniversary: Heart, memory: CalendarDays } as const;

/** "Coming up": birthdays, milestones with her and dated plans she remembers. */
export function UpcomingMoments({ className }: { className?: string }) {
  const { companion, replying } = useCompanion();
  const [moments, setMoments] = useState<Moment[] | null>(null);
  const wasReplying = useRef(false);

  useEffect(() => {
    let alive = true;
    const load = () => api.moments.list().then((m) => alive && setMoments(m)).catch(() => {});
    void load();
    window.addEventListener("focus", load);
    return () => {
      alive = false;
      window.removeEventListener("focus", load);
    };
  }, []);

  // New plans are picked up from the chat by a background job about half a
  // minute after a reply, so check again then.
  useEffect(() => {
    let t: number | undefined;
    if (wasReplying.current && !replying) {
      t = window.setTimeout(() => api.moments.list().then(setMoments).catch(() => {}), 40_000);
    }
    wasReplying.current = replying;
    return () => window.clearTimeout(t);
  }, [replying]);

  if (!moments || !companion) return null;
  const shown = moments.slice(0, 4);
  return (
    <section className={cn("surface p-4", className)} aria-labelledby="coming-up">
      <div className="flex items-center justify-between">
        <h3 id="coming-up" className="text-sm font-medium">Coming up</h3>
        <Link href="/app/memories" className="text-xs text-muted-foreground hover:text-foreground">Add a date</Link>
      </div>
      {shown.length === 0 ? (
        <p className="mt-2 text-xs leading-relaxed text-muted-foreground">
          Tell {companion.name} about exams, trips or birthdays and she&apos;ll remember the day.
        </p>
      ) : (
        <ul className="mt-3 grid gap-2">
          {shown.map((m) => {
            const Icon = ICON[m.kind];
            const today = m.days_away === 0;
            return (
              <li
                key={`${m.kind}-${m.memory_id ?? m.title}-${m.date}`}
                className={cn("flex items-center gap-3 rounded-xl px-2.5 py-2", today ? "bg-primary/15" : "bg-white/[0.03]", m.days_away < 0 && "opacity-60")}
              >
                <span className={cn("grid size-7 shrink-0 place-items-center rounded-full", today ? "bg-primary text-primary-foreground" : "bg-white/5 text-primary")}>
                  <Icon className="size-3.5" />
                </span>
                <span className="min-w-0 flex-1">
                  <span className="line-clamp-1 text-sm">{m.title}</span>
                  <span className="flex items-center gap-1 text-[11px] text-muted-foreground">
                    {relativeDay(m.days_away)}
                    {m.yearly && m.kind === "memory" && <Repeat className="size-3" aria-label="every year" />}
                  </span>
                </span>
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}
