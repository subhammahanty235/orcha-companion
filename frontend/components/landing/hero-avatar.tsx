"use client";

import { CompanionAvatar } from "@/components/avatar/companion-avatar";
import { DEFAULT_APPEARANCE } from "@/lib/options";

// Marketing preview only: these bubbles illustrate the product and are not a
// real conversation.
export function HeroAvatar() {
  return (
    <div className="relative mx-auto aspect-[4/5] w-full max-w-[520px]">
      <div aria-hidden className="absolute inset-[8%] rounded-[40%] bg-primary/10 blur-3xl" />
      <CompanionAvatar appearance={DEFAULT_APPEARANCE} framing="bust" greet />
      <div aria-hidden className="pointer-events-none absolute inset-0 hidden sm:block">
        <div className="absolute top-[18%] -left-2 max-w-[210px] rounded-2xl rounded-bl-md border border-white/10 bg-card/80 px-3.5 py-2.5 text-sm shadow-xl backdrop-blur-md md:-left-6">
          how did the interview go?? i&apos;ve been thinking about it all day
        </div>
        <div className="absolute right-0 bottom-[30%] max-w-[190px] rounded-2xl rounded-br-md bg-primary px-3.5 py-2.5 text-sm text-primary-foreground shadow-xl md:-right-4">
          they said second round next week 🙈
        </div>
        <div className="absolute bottom-[12%] left-[6%] flex items-center gap-2 rounded-full border border-white/10 bg-card/80 px-3 py-1.5 text-xs text-muted-foreground backdrop-blur-md">
          <span className="size-1.5 rounded-full bg-emerald-400" /> Remembers: interview on Tuesday
        </div>
      </div>
    </div>
  );
}
