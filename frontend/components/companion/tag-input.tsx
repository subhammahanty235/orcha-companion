"use client";

import { X } from "lucide-react";
import { useState } from "react";
import { Chip } from "@/components/ui-ext/field";
import { cn } from "@/lib/utils";

/** Free-text tags with suggestions. Enter or comma adds a tag. */
export function TagInput({
  id,
  value,
  onChange,
  suggestions = [],
  max = 10,
  placeholder,
  invalid,
}: {
  id: string;
  value: string[];
  onChange: (v: string[]) => void;
  suggestions?: string[];
  max?: number;
  placeholder?: string;
  invalid?: boolean;
}) {
  const [draft, setDraft] = useState("");
  const has = (t: string) => value.some((v) => v.toLowerCase() === t.toLowerCase());
  const add = (t: string) => {
    t = t.trim().slice(0, 40);
    if (!t || has(t) || value.length >= max) return;
    onChange([...value, t]);
  };
  const remove = (t: string) => onChange(value.filter((v) => v !== t));

  return (
    <div className="grid gap-2.5">
      <div
        className={cn(
          "flex min-h-9 flex-wrap items-center gap-1.5 rounded-lg border border-input bg-input/30 px-2 py-1.5 focus-within:border-ring focus-within:ring-3 focus-within:ring-ring/50",
          invalid && "border-destructive",
        )}
      >
        {value.map((t) => (
          <span key={t} className="inline-flex h-6 items-center gap-1 rounded-full bg-primary/15 pr-1 pl-2.5 text-xs">
            {t}
            <button type="button" onClick={() => remove(t)} aria-label={`Remove ${t}`} className="rounded-full p-0.5 hover:bg-white/10">
              <X className="size-3" />
            </button>
          </span>
        ))}
        <input
          id={id}
          value={draft}
          placeholder={value.length >= max ? `Up to ${max}` : placeholder}
          disabled={value.length >= max}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" || e.key === ",") {
              e.preventDefault();
              add(draft);
              setDraft("");
            } else if (e.key === "Backspace" && !draft && value.length) {
              remove(value[value.length - 1]);
            }
          }}
          onBlur={() => {
            if (draft) {
              add(draft);
              setDraft("");
            }
          }}
          className="h-6 min-w-24 flex-1 bg-transparent px-1 text-sm outline-none placeholder:text-muted-foreground"
        />
      </div>
      {suggestions.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {suggestions.filter((s) => !has(s)).slice(0, 10).map((s) => (
            <Chip key={s} onClick={() => add(s)} disabled={value.length >= max} className="h-7 text-xs">
              + {s}
            </Chip>
          ))}
        </div>
      )}
    </div>
  );
}
