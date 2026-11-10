"use client";

import { Shuffle } from "lucide-react";
import { Label } from "@/components/ui/label";
import type { ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Slider } from "@/components/ui/slider";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { Chip, Field, Swatch } from "@/components/ui-ext/field";
import {
  BANGS,
  BOUNDARIES,
  COMM_STYLES,
  EYE_COLORS,
  FACES,
  FREQUENCIES,
  HAIR_COLORS,
  HAIRSTYLES,
  INTEREST_SUGGESTIONS,
  LANGUAGES,
  MODES,
  OUTFIT_COLORS,
  OUTFITS,
  SKIN_TONES,
  STYLES,
  TOPIC_SUGGESTIONS,
  TRAITS,
} from "@/lib/options";
import { cn } from "@/lib/utils";
import type { Appearance, Identity, Personality, Relationship } from "@/types";
import { TagInput } from "./tag-input";

type Errors = Record<string, string>;

function Group({ title, children, action }: { title: string; children: ReactNode; action?: ReactNode }) {
  return (
    <div className="grid gap-3">
      <div className="flex items-center justify-between">
        <h3 className="text-[13px] font-medium text-foreground/90">{title}</h3>
        {action}
      </div>
      {children}
    </div>
  );
}

const selectClass =
  "h-9 w-full rounded-lg border border-input bg-input/30 px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50";

// ---------------------------------------------------------------- identity

export function IdentityEditor({ value, onChange, errors = {} }: { value: Identity; onChange: (v: Identity) => void; errors?: Errors }) {
  const set = <K extends keyof Identity>(k: K, v: Identity[K]) => onChange({ ...value, [k]: v });
  return (
    <div className="grid gap-5">
      <div className="grid gap-4 sm:grid-cols-[1fr_120px]">
        <Field id="name" label="Her name" error={errors.name}>
          <Input id="name" value={value.name} maxLength={40} onChange={(e) => set("name", e.target.value)} placeholder="e.g. Riya" aria-invalid={!!errors.name} />
        </Field>
        <Field id="age" label="Age" error={errors.age} hint="18 or older">
          <Input
            id="age"
            type="number"
            min={18}
            max={120}
            value={Number.isNaN(value.age) ? "" : value.age}
            onChange={(e) => set("age", parseInt(e.target.value, 10))}
            aria-invalid={!!errors.age}
          />
        </Field>
      </div>
      <Field id="biography" label="Short biography" hint="A few lines about her life and who she is." error={errors.biography}>
        <Textarea
          id="biography"
          value={value.biography}
          maxLength={1000}
          rows={3}
          onChange={(e) => set("biography", e.target.value)}
          placeholder="A graphic designer in Lisbon who collects vinyl, loves rainy evenings and always has a book in her bag."
          aria-invalid={!!errors.biography}
        />
      </Field>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field id="occupation" label="Occupation or background" hint="Optional" error={errors.occupation}>
          <Input id="occupation" value={value.occupation} maxLength={80} onChange={(e) => set("occupation", e.target.value)} placeholder="Designer, musician, student of life…" />
        </Field>
        <Field id="nationality" label="Cultural background" hint="Optional" error={errors.nationality}>
          <Input id="nationality" value={value.nationality} maxLength={60} onChange={(e) => set("nationality", e.target.value)} placeholder="e.g. Indian, Brazilian, French" />
        </Field>
      </div>
      <Field id="interests" label="Interests and hobbies" error={errors.interests}>
        <TagInput id="interests" value={value.interests} onChange={(v) => set("interests", v)} suggestions={INTEREST_SUGGESTIONS} max={12} placeholder="Type and press Enter" />
      </Field>
    </div>
  );
}

// ---------------------------------------------------------------- appearance

function pick<T>(arr: readonly T[]) {
  return arr[Math.floor(Math.random() * arr.length)];
}

export function randomAppearance(): Appearance {
  return {
    skin_tone: pick(SKIN_TONES),
    hairstyle: pick(HAIRSTYLES).value,
    hair_color: pick(HAIR_COLORS),
    eye_color: pick(EYE_COLORS),
    face: pick(FACES).value,
    outfit: pick(OUTFITS).value,
    outfit_color: pick(OUTFIT_COLORS),
    style: pick(STYLES).value,
    bangs: pick(BANGS).value,
    beauty_mark: Math.random() < 0.5,
  };
}

function ColorRow({ label, colors, value, onChange }: { label: string; colors: string[]; value: string; onChange: (c: string) => void }) {
  return (
    <Group title={label}>
      <div className="flex flex-wrap items-center gap-2">
        {colors.map((c) => (
          <Swatch key={c} color={c} label={`${label} ${c}`} selected={value.toLowerCase() === c} onClick={() => onChange(c)} />
        ))}
        <label className="relative size-8 cursor-pointer overflow-hidden rounded-full ring-1 ring-white/15 focus-within:ring-2 focus-within:ring-ring" title="Custom colour">
          <span className="absolute inset-0 bg-[conic-gradient(red,yellow,lime,cyan,blue,magenta,red)] opacity-80" />
          <input type="color" aria-label={`Custom ${label.toLowerCase()}`} value={value} onChange={(e) => onChange(e.target.value)} className="absolute inset-0 cursor-pointer opacity-0" />
        </label>
      </div>
    </Group>
  );
}

export function AppearanceEditor({ value, onChange, section }: { value: Appearance; onChange: (v: Appearance) => void; section?: "look" | "style" }) {
  const set = <K extends keyof Appearance>(k: K, v: Appearance[K]) => onChange({ ...value, [k]: v });
  const look = (
    <>
      <ColorRow label="Skin tone" colors={SKIN_TONES} value={value.skin_tone} onChange={(c) => set("skin_tone", c)} />
      <Group title="Face shape">
        <div className="flex flex-wrap gap-1.5">
          {FACES.map((f) => <Chip key={f.value} selected={value.face === f.value} onClick={() => set("face", f.value)}>{f.label}</Chip>)}
        </div>
      </Group>
      <ColorRow label="Eye colour" colors={EYE_COLORS} value={value.eye_color} onChange={(c) => set("eye_color", c)} />
      <Group title="Hairstyle">
        <div className="flex flex-wrap gap-1.5">
          {HAIRSTYLES.map((h) => <Chip key={h.value} selected={value.hairstyle === h.value} onClick={() => set("hairstyle", h.value)}>{h.label}</Chip>)}
        </div>
      </Group>
      <Group title="Fringe">
        <div className="flex flex-wrap gap-1.5">
          {BANGS.map((b) => <Chip key={b.value} selected={(value.bangs ?? "side_part") === b.value} onClick={() => set("bangs", b.value)}>{b.label}</Chip>)}
        </div>
      </Group>
      <ColorRow label="Hair colour" colors={HAIR_COLORS} value={value.hair_color} onChange={(c) => set("hair_color", c)} />
      <div className="flex items-center justify-between gap-3">
        <Label htmlFor="beauty-mark" className="text-[13px] text-foreground/90">Beauty mark under the eye</Label>
        <Switch id="beauty-mark" checked={!!value.beauty_mark} onCheckedChange={(v) => set("beauty_mark", v)} />
      </div>
    </>
  );
  const style = (
    <>
      <Group title="Outfit">
        <div className="flex flex-wrap gap-1.5">
          {OUTFITS.map((o) => <Chip key={o.value} selected={value.outfit === o.value} onClick={() => set("outfit", o.value)}>{o.label}</Chip>)}
        </div>
      </Group>
      <ColorRow label="Outfit colour" colors={OUTFIT_COLORS} value={value.outfit_color} onChange={(c) => set("outfit_color", c)} />
      <Group title="Overall style">
        <div className="grid grid-cols-2 gap-2">
          {STYLES.map((s) => (
            <button
              key={s.value}
              type="button"
              aria-pressed={value.style === s.value}
              onClick={() => set("style", s.value)}
              className={cn(
                "rounded-xl border px-3 py-2.5 text-left transition-all outline-none focus-visible:ring-2 focus-visible:ring-ring",
                value.style === s.value ? "border-primary/60 bg-primary/10" : "border-border hover:border-white/20",
              )}
            >
              <span className="block text-sm">{s.label}</span>
              <span className="block text-xs text-muted-foreground">{s.hint}</span>
            </button>
          ))}
        </div>
      </Group>
    </>
  );
  return (
    <div className="grid gap-6">
      {section !== "style" && look}
      {section !== "look" && style}
      {!section && (
        <Button type="button" variant="outline" onClick={() => onChange({ ...randomAppearance(), model_url: value.model_url })}>
          <Shuffle /> Surprise me
        </Button>
      )}
    </div>
  );
}

// ---------------------------------------------------------------- personality

export function PersonalityEditor({ value, onChange, errors = {} }: { value: Personality; onChange: (v: Personality) => void; errors?: Errors }) {
  const set = <K extends keyof Personality>(k: K, v: Personality[K]) => onChange({ ...value, [k]: v });
  return (
    <div className="grid gap-8">
      <Group title="Her nature">
        <div className="grid gap-5 rounded-2xl border border-border bg-white/[0.015] p-4 sm:p-5">
          {TRAITS.map((t) => {
            const v = value.traits[t.key];
            return (
              <div key={t.key} className="grid gap-2">
                <div className="flex justify-between text-xs">
                  <span className={cn(v < 45 ? "text-foreground" : "text-muted-foreground")}>{t.low}</span>
                  <span className={cn(v > 55 ? "text-foreground" : "text-muted-foreground")}>{t.high}</span>
                </div>
                <Slider
                  value={[v]}
                  min={0}
                  max={100}
                  step={1}
                  aria-label={`${t.low} to ${t.high}`}
                  onValueChange={(nv) => set("traits", { ...value.traits, [t.key]: Array.isArray(nv) ? nv[0] : nv })}
                />
              </div>
            );
          })}
        </div>
      </Group>

      <Group title="How she texts">
        <div className="grid gap-2 sm:grid-cols-2">
          {COMM_STYLES.map((c) => (
            <button
              key={c.value}
              type="button"
              aria-pressed={value.communication_style === c.value}
              onClick={() => set("communication_style", c.value)}
              className={cn(
                "rounded-xl border px-3.5 py-3 text-left transition-all outline-none focus-visible:ring-2 focus-visible:ring-ring",
                value.communication_style === c.value ? "border-primary/60 bg-primary/10" : "border-border hover:border-white/20",
              )}
            >
              <span className="block text-sm">{c.label}</span>
              <span className="block text-xs text-muted-foreground">{c.hint}</span>
            </button>
          ))}
        </div>
      </Group>

      <div className="grid gap-4 sm:grid-cols-2">
        <Field id="language" label="Preferred language" error={errors["personality.language"]}>
          <select id="language" className={selectClass} value={value.language} onChange={(e) => set("language", e.target.value)}>
            {LANGUAGES.map((l) => <option key={l.value} value={l.value}>{l.label}</option>)}
          </select>
        </Field>
        <Field id="pet_name" label="Her pet name for you" hint="Optional, e.g. babe, jaan, love" error={errors["personality.pet_name"]}>
          <Input id="pet_name" value={value.pet_name} maxLength={20} onChange={(e) => set("pet_name", e.target.value)} />
        </Field>
      </div>

      <Field id="topics" label="Favourite topics" error={errors["personality.favourite_topics"]}>
        <TagInput id="topics" value={value.favourite_topics} onChange={(v) => set("favourite_topics", v)} suggestions={TOPIC_SUGGESTIONS} max={10} placeholder="Type and press Enter" />
      </Field>

      <Group title="Boundaries and conversation preferences">
        <div className="flex flex-wrap gap-1.5">
          {BOUNDARIES.map((b) => {
            const on = value.boundaries.includes(b.value);
            return (
              <Chip key={b.value} selected={on} onClick={() => set("boundaries", on ? value.boundaries.filter((x) => x !== b.value) : [...value.boundaries, b.value])}>
                {b.label}
              </Chip>
            );
          })}
        </div>
        <Textarea
          aria-label="Other boundaries"
          value={value.boundaries_note}
          maxLength={300}
          rows={2}
          onChange={(e) => set("boundaries_note", e.target.value)}
          placeholder="Anything else she should avoid or keep in mind (optional)"
        />
        {errors["personality.boundaries_note"] && <p className="text-xs text-destructive">{errors["personality.boundaries_note"]}</p>}
      </Group>

      <Field
        id="custom"
        label="Describe her personality in your own words"
        hint="Optional. Used alongside the dials above."
        error={errors["personality.custom_description"]}
      >
        <Textarea
          id="custom"
          value={value.custom_description}
          maxLength={600}
          rows={3}
          onChange={(e) => set("custom_description", e.target.value)}
          placeholder="Sarcastic but soft underneath. Gets excited about tiny things. Hates small talk, loves deep 2am conversations."
        />
      </Field>
    </div>
  );
}

// ---------------------------------------------------------------- relationship

export function RelationshipEditor({ value, onChange }: { value: Relationship; onChange: (v: Relationship) => void }) {
  return (
    <div className="grid gap-6">
      <Group title="Kind of companionship">
        <div className="grid gap-2 sm:grid-cols-3">
          {MODES.map((m) => (
            <button
              key={m.value}
              type="button"
              aria-pressed={value.mode === m.value}
              onClick={() => onChange({ ...value, mode: m.value })}
              className={cn(
                "rounded-xl border p-3.5 text-left transition-all outline-none focus-visible:ring-2 focus-visible:ring-ring",
                value.mode === m.value ? "border-primary/60 bg-primary/10" : "border-border hover:border-white/20",
              )}
            >
              <span className="block text-sm font-medium">{m.label}</span>
              <span className="mt-1 block text-xs text-muted-foreground">{m.hint}</span>
            </button>
          ))}
        </div>
      </Group>
      <Group title="How much you'd like to chat">
        <div className="flex flex-wrap gap-1.5">
          {FREQUENCIES.map((f) => (
            <Chip key={f.value} selected={value.chat_frequency === f.value} onClick={() => onChange({ ...value, chat_frequency: f.value })}>
              {f.label}
            </Chip>
          ))}
        </div>
      </Group>
    </div>
  );
}
