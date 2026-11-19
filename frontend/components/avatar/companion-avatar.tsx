"use client";

import { Sparkles } from "lucide-react";
import dynamic from "next/dynamic";
import { useEffect, useState } from "react";
import { useCompanionMaybe } from "@/hooks/use-companion";
import { useSession } from "@/hooks/use-session";
import { withoutAdultOptions } from "@/lib/options";
import { cn } from "@/lib/utils";
import type { Appearance } from "@/types";
import type { BadgeStatus } from "@/hooks/use-companion";
import type { Emote, Gesture, Mood, Reaction } from "./avatar-model";
import type { Framing } from "./avatar-scene";

// WebGL only runs in the browser, so the scene is loaded client-side.
const AvatarScene = dynamic(() => import("./avatar-scene"), {
  ssr: false,
  loading: () => <AvatarLoading />,
});

/** How long she stays hidden while changing outfit: as long as the fade-out, so the swap is never seen. */
const SWAP_MS = 1000;

/** How long each emote holds before she relaxes. */
const EMOTE_MS: Record<Emote, number> = { happy: 2400, shy: 4000, angry: 3600, sad: 4000, surprised: 2600 };

function AvatarLoading() {
  return (
    <div className="grid h-full w-full place-items-center">
      <div className="size-24 animate-pulse rounded-full bg-gradient-to-b from-muted to-transparent" />
    </div>
  );
}

export function CompanionAvatar({
  appearance,
  framing,
  interactive,
  animate,
  className,
  glow = true,
  gesture,
  greet,
  reactive,
  live,
}: {
  appearance: Appearance;
  framing?: Framing;
  interactive?: boolean;
  animate?: boolean;
  className?: string;
  glow?: boolean;
  /** Hold one gesture (previews). */
  gesture?: Gesture;
  /** Wave hello when she appears. */
  greet?: boolean;
  /** React to the conversation: thoughtful while replying, happy when the reply lands. */
  reactive?: boolean;
  /** Her live avatar: fades out while she is getting changed into an outfit the user asked for. */
  live?: boolean;
}) {
  // Her live avatar changes outfit with a short effect: she fades out in the
  // old outfit, the outfit is swapped while she is hidden, and she fades back in.
  const [worn, setWorn] = useState({ outfit: appearance.outfit, color: appearance.outfit_color });
  const swapping =
    !!live && (worn.outfit !== appearance.outfit || worn.color.toLowerCase() !== appearance.outfit_color.toLowerCase());
  useEffect(() => {
    if (!swapping) return;
    const next = { outfit: appearance.outfit, color: appearance.outfit_color };
    const t = window.setTimeout(() => setWorn(next), SWAP_MS);
    return () => window.clearTimeout(t);
  }, [swapping, appearance.outfit, appearance.outfit_color]);
  const shown = swapping ? { ...appearance, outfit: worn.outfit, outfit_color: worn.color } : appearance;
  // Adult options only render for age-verified users (e.g. after a later age flag).
  const verified = !!useSession().user?.age_verified;
  const look = verified ? shown : withoutAdultOptions(shown);
  const ctx = useCompanionMaybe();
  const replying = reactive ? !!ctx?.replying : false;
  const changing = !!live && ctx?.presence?.kind === "changing";
  const state = reactive ? ctx?.presence?.state : undefined;
  // While she replies she is awake, whatever her routine says.
  const mood: Mood = replying || !state || state === "available" ? "awake" : state === "busy" || state === "away" ? "away" : state;
  const [reaction, setReaction] = useState<Reaction>("idle");
  // Thinking while she replies; back to idle if the reply ends without an emote (it failed).
  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect
    if (replying) setReaction("thinking");
    else setReaction((r) => (r === "thinking" ? "idle" : r));
  }, [replying]);
  // Her emote for each message she sends (it lands just before replying ends, so it wins).
  const emote = reactive ? ctx?.emote : null;
  useEffect(() => {
    if (!emote) return;
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setReaction(emote.kind);
    const t = window.setTimeout(() => setReaction("idle"), EMOTE_MS[emote.kind]);
    return () => window.clearTimeout(t);
  }, [emote]);
  return (
    <div className={cn("relative h-full w-full", className)}>
      {glow && <div aria-hidden className="glow-backdrop pointer-events-none absolute inset-0" />}
      {changing && (
        <div className="absolute inset-0 z-10 grid place-items-center p-6 text-center animate-in fade-in-0 duration-1000">
          <p className="text-sm text-muted-foreground">Getting changed… back in a few minutes</p>
        </div>
      )}
      {swapping && !changing && (
        <div className="absolute inset-0 z-10 grid place-items-center animate-in fade-in-0 duration-500">
          <span className="flex items-center gap-1.5 rounded-full bg-background/70 px-3 py-1 text-sm text-muted-foreground backdrop-blur">
            <Sparkles className="size-4 animate-pulse text-primary" />
            Changing…
          </span>
        </div>
      )}
      <div
        className={cn(
          "absolute inset-0 transition-[filter,opacity] duration-1000",
          changing && "pointer-events-none opacity-0 blur-sm",
          swapping && "pointer-events-none opacity-0 blur-md brightness-150",
          mood === "sleeping" && "opacity-90 brightness-[0.82] saturate-[0.8]",
          mood === "resting" && "brightness-[0.92] saturate-[0.9]",
          mood === "away" && "opacity-[0.92]",
        )}
        // Fade out the cut-off body below the frame; nothing is cut off head to toe.
        style={look.full_body ? undefined : { maskImage: "linear-gradient(to bottom, black 72%, transparent 98%)", WebkitMaskImage: "linear-gradient(to bottom, black 72%, transparent 98%)" }}
      >
        <AvatarScene appearance={look} framing={framing} interactive={interactive} animate={animate} gesture={gesture} reaction={reaction} greet={greet} mood={mood} />
      </div>
    </div>
  );
}

/** A small 2D badge for message lists and nav, coloured from her look. */
export function AvatarBadge({
  appearance,
  name,
  size = 32,
  status,
  className,
}: {
  appearance?: Appearance;
  name: string;
  size?: number;
  status?: BadgeStatus;
  className?: string;
}) {
  const hair = appearance?.hair_color ?? "#3b2219";
  const skin = appearance?.skin_tone ?? "#e0ac8a";
  const outfit = appearance?.outfit_color ?? "#c9a7eb";
  return (
    <span className={cn("relative inline-flex shrink-0", className)} style={{ width: size, height: size }}>
      <span
        aria-hidden
        className="flex size-full items-center justify-center rounded-full font-medium text-white/95 ring-1 ring-foreground/10"
        style={{
          background: `radial-gradient(circle at 50% 38%, ${skin} 0 34%, transparent 35%), radial-gradient(circle at 50% 30%, ${hair} 0 48%, transparent 49%), linear-gradient(160deg, ${outfit}, ${hair})`,
          fontSize: size * 0.38,
        }}
      />
      <span className="sr-only">{name}</span>
      {status && (
        <span
          aria-hidden
          className={cn(
            "absolute right-0 bottom-0 rounded-full ring-2 ring-background",
            status === "online" && "bg-emerald-400",
            (status === "busy" || status === "away") && "bg-amber-400",
            status === "resting" && "bg-violet-400",
            status === "sleeping" && "bg-indigo-400",
            status === "offline" && "bg-zinc-500",
          )}
          style={{ width: Math.max(8, size * 0.26), height: Math.max(8, size * 0.26) }}
        />
      )}
    </span>
  );
}
