"use client";

import { Popover } from "@base-ui/react/popover";
import { ChevronDown, MoonStar, Sparkles, Sun } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { toast } from "sonner";
import { buttonVariants } from "@/components/ui/button";
import { Spinner } from "@/components/ui-ext/field";
import { useCompanion } from "@/hooks/use-companion";
import { api, errorMessage } from "@/lib/api";
import { PRESENCE, presenceCopy, presenceReason } from "@/lib/presence";
import { cn } from "@/lib/utils";
import type { PresenceState } from "@/types";

/** A small status dot that gently animates for her current state. */
export function PresenceDot({ state, className }: { state: PresenceState; className?: string }) {
  const p = PRESENCE[state];
  return (
    <span className={cn("relative inline-flex size-2 shrink-0", className)} aria-hidden>
      {state === "available" && <span className={cn("presence-halo absolute inset-0 rounded-full", p.dot)} />}
      <span
        className={cn(
          "relative size-2 rounded-full transition-colors duration-700",
          p.dot,
          (state === "resting" || state === "sleeping") && "presence-breathe",
        )}
      />
    </span>
  );
}

/**
 * Her availability in the conversation header: a status line that opens a
 * popover explaining why, with the controls the user has over it. It never
 * blocks sending: she can always be written to.
 */
export function StatusIndicator({ className, align = "start" }: { className?: string; align?: "start" | "center" | "end" }) {
  const { companion, presence, setPresence, availabilityLabel, replying, ai, offline: unreachable } = useCompanion();
  const [busy, setBusy] = useState<string | null>(null);
  const name = companion?.name ?? "She";
  const state: PresenceState = presence?.state ?? "available";
  const copy = presenceCopy(presence);
  const notConfigured = ai !== null && !ai.configured;
  const offline = notConfigured || unreachable;

  async function change(label: string, body: Parameters<typeof api.availability.update>[0]) {
    setBusy(label);
    try {
      setPresence(await api.availability.update(body));
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setBusy(null);
    }
  }

  return (
    <Popover.Root>
      <Popover.Trigger
        className={cn(
          "group inline-flex max-w-full items-center gap-1.5 rounded-full py-0.5 text-xs text-muted-foreground transition-colors outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50",
          className,
        )}
        aria-label={`${name} is ${availabilityLabel.toLowerCase()}. Show details`}
      >
        {offline ? <span className="size-2 shrink-0 rounded-full bg-zinc-500" aria-hidden /> : <PresenceDot state={replying ? "available" : state} />}
        <span key={availabilityLabel} className="truncate animate-in fade-in-0 duration-500" aria-live="polite">
          {availabilityLabel}
        </span>
        <ChevronDown className="size-3 shrink-0 opacity-60 transition-transform group-data-[popup-open]:rotate-180" />
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Positioner sideOffset={8} align={align} className="isolate z-50">
          <Popover.Popup className="w-[min(20rem,calc(100vw-2rem))] origin-(--transform-origin) rounded-2xl border border-border bg-popover p-4 text-popover-foreground shadow-lg outline-none data-open:animate-in data-open:fade-in-0 data-open:zoom-in-95 data-closed:animate-out data-closed:fade-out-0 data-closed:zoom-out-95">
            <div className="flex items-center gap-2.5">
              {offline ? <span className="size-2 shrink-0 rounded-full bg-zinc-500" aria-hidden /> : <PresenceDot state={state} />}
              <Popover.Title className={cn("text-sm font-medium", offline ? "text-muted-foreground" : copy.tone)}>
                {notConfigured ? "Not connected" : offline ? "Offline" : copy.label}
              </Popover.Title>
            </div>
            <Popover.Description className="mt-2 text-sm leading-relaxed text-foreground/90">
              {notConfigured
                ? `The AI model isn't connected, so ${name} can't reply right now.`
                : offline
                  ? `${name} is offline right now. You can still write to her; she'll reply as soon as she's back.`
                  : copy.description(name)}
            </Popover.Description>
            {presence && !offline && <p className="mt-1.5 text-xs text-muted-foreground">{presenceReason(presence)}</p>}

            {presence && !offline && (
              <div className="mt-4 grid gap-2">
                {state !== "available" ? (
                  <button
                    type="button"
                    disabled={!!busy}
                    onClick={() => void change("back", { state: "available" })}
                    className={cn(buttonVariants({ size: "sm" }), "w-full justify-center")}
                  >
                    {busy === "back" ? <Spinner /> : <Sun />} Ask her to come back
                  </button>
                ) : (
                  <button
                    type="button"
                    disabled={!!busy}
                    onClick={() => void change("rest", { state: "sleeping" })}
                    className={cn(buttonVariants({ size: "sm", variant: "outline" }), "w-full justify-center")}
                  >
                    {busy === "rest" ? <Spinner /> : <MoonStar />} Let her rest until morning
                  </button>
                )}
                {presence.reason === "override" && (
                  <button
                    type="button"
                    disabled={!!busy}
                    onClick={() => void change("routine", { state: "" })}
                    className={cn(buttonVariants({ size: "sm", variant: "ghost" }), "w-full justify-center")}
                  >
                    {busy === "routine" ? <Spinner /> : <Sparkles />} Back to her usual rhythm
                  </button>
                )}
              </div>
            )}

            <div className="mt-4 border-t border-border pt-3 text-[11px] leading-relaxed text-muted-foreground">
              Her routine is simulated: {name} is an AI. You can message her any time.{" "}
              <Popover.Close
                nativeButton={false}
                render={<Link href="/app/rhythm" className="text-foreground underline-offset-4 hover:underline" />}
              >
                Her Daily Rhythm
              </Popover.Close>
            </div>
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  );
}
