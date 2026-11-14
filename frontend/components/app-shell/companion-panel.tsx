"use client";

import { Heart, Palette } from "lucide-react";
import Link from "next/link";
import { CompanionAvatar } from "@/components/avatar/companion-avatar";
import { buttonVariants } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { useCompanion } from "@/hooks/use-companion";
import { MODES, traitSummary } from "@/lib/options";
import { StatusIndicator } from "@/components/rhythm/status-indicator";
import { UpcomingMoments } from "./upcoming-moments";
import { cn } from "@/lib/utils";
import { todaysAppearance } from "@/lib/look";

/** The right-hand companion panel: avatar, status and shortcuts. */
export function CompanionPanel({ className }: { className?: string }) {
  const { companion, asleep } = useCompanion();
  if (!companion) {
    return (
      <div className={cn("flex flex-col gap-4 p-5", className)}>
        <Skeleton className="h-[420px] w-full rounded-3xl" />
        <Skeleton className="h-6 w-32" />
        <Skeleton className="h-4 w-48" />
      </div>
    );
  }
  const traits = traitSummary(companion.personality.traits);
  const blurb = companion.biography || `${traits.join(", ").toLowerCase() || "warm and easygoing"}.`;
  return (
    <div className={cn("flex flex-col gap-5 p-5", className)}>
      <div className="surface relative h-[min(52vh,460px)] min-h-[320px] overflow-hidden">
        <CompanionAvatar appearance={todaysAppearance(companion, asleep)} framing="bust" interactive reactive greet live />
      </div>
      <div>
        <div className="flex items-center justify-between gap-3">
          <h2 className="font-display text-3xl">{companion.name}</h2>
          <StatusIndicator align="end" className="border border-border px-2.5 py-1" />
        </div>
        <p className="mt-1 text-xs text-muted-foreground">
          {companion.age} · {MODES.find((m) => m.value === companion.relationship.mode)?.label}
          {traits.length > 0 && ` · ${traits.join(" · ")}`}
        </p>
        <p className="mt-3 line-clamp-3 text-sm leading-relaxed text-muted-foreground">{blurb}</p>
      </div>
      <UpcomingMoments />
      <div className="grid grid-cols-2 gap-2">
        <Link href="/app/personalise?tab=appearance" className={cn(buttonVariants({ variant: "outline" }), "h-9")}>
          <Palette /> Customise
        </Link>
        <Link href="/app/personalise?tab=relationship" className={cn(buttonVariants({ variant: "outline" }), "h-9")}>
          <Heart /> Relationship
        </Link>
      </div>
    </div>
  );
}
