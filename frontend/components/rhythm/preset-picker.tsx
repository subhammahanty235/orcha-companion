"use client";

import { Check, Coffee, MoonStar, Sun } from "lucide-react";
import type { ReactNode } from "react";
import { Switch } from "@/components/ui/switch";
import { cn } from "@/lib/utils";
import type { RhythmPreset } from "@/types";

export const PRESETS: { value: Exclude<RhythmPreset["style"], "">; title: string; text: string; icon: ReactNode }[] = [
  { value: "natural", title: "Natural", text: "She follows an adaptive routine with occasional breaks and night-time rest.", icon: <MoonStar className="size-5" /> },
  { value: "balanced", title: "Balanced", text: "She follows a gentle routine but rarely interrupts conversations.", icon: <Coffee className="size-5" /> },
  { value: "always", title: "Always Around", text: "She's available whenever you open the conversation. No simulated breaks or sleeping routine.", icon: <Sun className="size-5" /> },
];

/** The optional onboarding step: how she spends her day. */
export function PresetPicker({ value, onChange }: { value: RhythmPreset; onChange: (v: RhythmPreset) => void }) {
  return (
    <div className="grid gap-8">
      <div role="radiogroup" aria-label="How she spends her day" className="grid gap-3">
        {PRESETS.map((p) => {
          const selected = value.style === p.value;
          return (
            <button
              key={p.value}
              type="button"
              role="radio"
              aria-checked={selected}
              onClick={() => onChange({ ...value, style: selected ? "" : p.value })}
              className={cn(
                "flex items-start gap-4 rounded-2xl border p-4 text-left transition-all outline-none focus-visible:ring-2 focus-visible:ring-ring",
                selected ? "border-primary/50 bg-primary/10" : "border-border bg-white/[0.02] hover:border-white/20",
              )}
            >
              <span className={cn("grid size-10 shrink-0 place-items-center rounded-full", selected ? "bg-primary text-primary-foreground" : "bg-white/5 text-primary")}>
                {p.icon}
              </span>
              <span className="min-w-0 flex-1">
                <span className="block font-medium">{p.title}</span>
                <span className="mt-1 block text-sm text-muted-foreground">{p.text}</span>
              </span>
              <span className={cn("mt-1 grid size-5 shrink-0 place-items-center rounded-full border", selected ? "border-primary bg-primary text-primary-foreground" : "border-border")}>
                {selected && <Check className="size-3" />}
              </span>
            </button>
          );
        })}
      </div>
      <label className="flex cursor-pointer items-start justify-between gap-4 rounded-2xl border border-border bg-white/[0.02] p-4">
        <span>
          <span className="block text-sm font-medium">Let her message you first</span>
          <span className="mt-1 block text-xs leading-relaxed text-muted-foreground">
            Now and then: a good morning, a birthday wish, asking how something went. Never in your quiet hours, and she won&apos;t
            double-text if you don&apos;t reply.
          </span>
        </span>
        <Switch
          checked={value.proactive_enabled}
          onCheckedChange={(v) => onChange({ ...value, proactive_enabled: v })}
          aria-label="Let her message you first"
          className="mt-0.5 shrink-0"
        />
      </label>
      <p className="text-xs text-muted-foreground">
        Optional. You can skip this and fine-tune everything later in Her Daily Rhythm. Her routine is simulated: she&apos;s an AI, and
        you can always message her.
      </p>
    </div>
  );
}
