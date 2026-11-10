"use client";

import { Sparkles } from "lucide-react";
import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Skeleton } from "@/components/ui/skeleton";
import { useCompanionMaybe } from "@/hooks/use-companion";
import { api, errorMessage } from "@/lib/api";
import { PRESENCE } from "@/lib/presence";
import { cn } from "@/lib/utils";
import type { RhythmPreviewItem } from "@/types";
import { PresenceDot } from "./status-indicator";

export const selectClass =
  "h-10 w-full rounded-xl border border-input bg-input/30 px-3 text-sm outline-none transition-colors focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 disabled:opacity-50";

/** "22:30" → "10:30 PM". */
export function clockLabel(hhmm: string) {
  const [h, m] = hhmm.split(":").map(Number);
  return new Date(2000, 0, 1, h, m).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
}

export function hourName(h: number) {
  return new Date(2000, 0, 1, h).toLocaleTimeString([], { hour: "numeric" });
}

const HALF_HOURS = Array.from({ length: 48 }, (_, i) => `${String(Math.floor(i / 2)).padStart(2, "0")}:${i % 2 ? "30" : "00"}`);

/** A time picker in half-hour steps. */
export function TimeSelect({ id, value, onChange, disabled }: { id: string; value: string; onChange: (v: string) => void; disabled?: boolean }) {
  const options = HALF_HOURS.includes(value) ? HALF_HOURS : [...HALF_HOURS, value].sort();
  return (
    <select id={id} className={selectClass} value={value} disabled={disabled} onChange={(e) => onChange(e.target.value)}>
      {options.map((t) => <option key={t} value={t}>{clockLabel(t)}</option>)}
    </select>
  );
}

export function HourSelect({ id, value, onChange, disabled }: { id: string; value: number; onChange: (h: number) => void; disabled?: boolean }) {
  return (
    <select id={id} className={selectClass} value={value} disabled={disabled} onChange={(e) => onChange(+e.target.value)}>
      {Array.from({ length: 24 }, (_, h) => <option key={h} value={h}>{hourName(h)}</option>)}
    </select>
  );
}

/** A segmented control for a few mutually exclusive choices. */
export function Segmented<T extends string>({
  value,
  onChange,
  options,
  label,
  disabled,
}: {
  value: T;
  onChange: (v: T) => void;
  options: { value: T; label: string }[];
  label: string;
  disabled?: boolean;
}) {
  return (
    <div role="radiogroup" aria-label={label} className={cn("grid auto-cols-fr grid-flow-col rounded-xl border border-border bg-white/[0.02] p-1", disabled && "opacity-50")}>
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          role="radio"
          aria-checked={value === o.value}
          disabled={disabled}
          onClick={() => onChange(o.value)}
          className={cn(
            "min-h-9 rounded-lg px-2 text-[13px] transition-all outline-none focus-visible:ring-2 focus-visible:ring-ring",
            value === o.value ? "bg-primary/20 text-foreground shadow-sm ring-1 ring-primary/30" : "text-muted-foreground hover:text-foreground",
          )}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

const KIND_LABEL: Record<RhythmPreviewItem["kind"], string> = {
  day: "Available",
  break: "",
  back: "Back again",
  wind_down: "Winding down",
  sleep: "Resting for the night",
};

/** "Preview her routine": an example day, not her real schedule. */
export function RoutinePreview({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const ctx = useCompanionMaybe();
  const name = ctx?.companion?.name ?? "She";
  const [data, setData] = useState<{ adaptive: boolean; items: RhythmPreviewItem[] } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    if (!open) return;
    let alive = true;
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setError(null);
    api.rhythm.preview().then((p) => alive && setData(p)).catch((e) => alive && setError(errorMessage(e)));
    return () => {
      alive = false;
    };
  }, [open, attempt]);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Preview her routine</DialogTitle>
          <DialogDescription>
            An example day with your current settings. This is a preview, not her real schedule, and the lines are examples:
            her real messages are written in the moment, in her own voice.
          </DialogDescription>
        </DialogHeader>
        {data && !data.adaptive && (
          <p className="rounded-xl border border-amber-400/25 bg-amber-400/[0.07] px-3 py-2 text-xs text-amber-100/90">
            Adaptive availability is off, so right now {name} stays around all day. Turn it on to follow this rhythm.
          </p>
        )}
        {error ? (
          <div className="grid justify-items-start gap-2 text-sm">
            <p className="text-muted-foreground">Couldn&apos;t load the preview: {error}</p>
            <Button size="sm" variant="outline" onClick={() => setAttempt((a) => a + 1)}>Try again</Button>
          </div>
        ) : !data ? (
          <div className="grid gap-3">{[0, 1, 2, 3].map((i) => <Skeleton key={i} className="h-14 rounded-xl" />)}</div>
        ) : (
          <ol className="relative grid gap-4 pl-5 before:absolute before:top-2 before:bottom-2 before:left-[3px] before:w-px before:bg-border">
            {data.items.map((it, i) => (
              <li key={i} className="relative animate-in fade-in-0 slide-in-from-bottom-1 duration-500" style={{ animationDelay: `${i * 60}ms`, animationFillMode: "both" }}>
                <PresenceDot state={it.state} className="absolute top-1.5 -left-5" />
                <p className="flex items-baseline gap-2 text-sm">
                  <span className="w-16 shrink-0 text-xs text-muted-foreground tabular-nums">{clockLabel(it.time)}</span>
                  <span className={PRESENCE[it.state].tone}>{KIND_LABEL[it.kind] || PRESENCE[it.state].label}</span>
                </p>
                <p className="mt-1.5 ml-[4.5rem] inline-block max-w-[85%] rounded-2xl rounded-bl-md bg-card px-3 py-1.5 text-[13px] ring-1 ring-white/5">
                  {it.example}
                </p>
              </li>
            ))}
          </ol>
        )}
        <p className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
          <Sparkles className="size-3" /> She doesn&apos;t announce every change, and never interrupts a conversation for a break.
        </p>
      </DialogContent>
    </Dialog>
  );
}
