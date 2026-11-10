"use client";

import { ArrowLeft, ArrowRight, Check, Heart, LogOut, MessageCircle, Sparkles } from "lucide-react";
import { useRouter } from "next/navigation";
import { useEffect, useMemo, useState } from "react";
import { toast } from "sonner";
import { CompanionAvatar } from "@/components/avatar/companion-avatar";
import { Logo } from "@/components/brand/logo";
import {
  AppearanceEditor,
  IdentityEditor,
  PersonalityEditor,
  RelationshipEditor,
} from "@/components/companion/editors";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Spinner } from "@/components/ui-ext/field";
import { useGuard } from "@/hooks/use-session";
import { api, ApiError, errorMessage, type CreateCompanionInput } from "@/lib/api";
import { PRESETS, PresetPicker } from "@/components/rhythm/preset-picker";
import { COMM_STYLES, DEFAULT_APPEARANCE, DEFAULT_PERSONALITY, LANGUAGES, MODES, traitSummary } from "@/lib/options";
import { cn } from "@/lib/utils";

const STEPS = [
  { key: "identity", title: "Who is she?", sub: "Start with the basics. Everything can be changed later." },
  { key: "look", title: "Her look", sub: "Drag to turn her around. Every detail updates live." },
  { key: "personality", title: "Her personality", sub: "Set the dials. This shapes how she talks to you." },
  { key: "relationship", title: "Your relationship", sub: "What kind of companionship do you want?" },
  { key: "day", title: "How should she spend her day?", sub: "Pick a rhythm for her, or skip this and decide later." },
  { key: "preview", title: "Meet her", sub: "Check everything, then bring her to life." },
] as const;

const DRAFT_KEY = "orcha.onboarding.draft";

function initialDraft(): CreateCompanionInput {
  return {
    name: "",
    age: 24,
    biography: "",
    nationality: "",
    occupation: "",
    interests: [],
    appearance: DEFAULT_APPEARANCE,
    personality: DEFAULT_PERSONALITY,
    relationship: { mode: "romantic", chat_frequency: "regular" },
    daily_rhythm: { style: "", proactive_enabled: false },
  };
}

function loadDraft(): CreateCompanionInput {
  try {
    const raw = sessionStorage.getItem(DRAFT_KEY);
    if (raw) {
      // Drafts saved by older versions may carry fields the API no longer takes.
      const saved = JSON.parse(raw);
      delete saved.proactive;
      return { ...initialDraft(), ...saved };
    }
  } catch {}
  return initialDraft();
}

/** Which step a server field error belongs to. */
function stepForField(field: string) {
  if (field.startsWith("appearance.")) return 1;
  if (field.startsWith("personality.")) return 2;
  if (field.startsWith("relationship.")) return 3;
  if (field.startsWith("daily_rhythm.")) return 4;
  return 0;
}

export default function OnboardingPage() {
  const { ready, signOut, setSession, user } = useGuard("none");
  const router = useRouter();
  const [step, setStep] = useState(0);
  const [draft, setDraft] = useState<CreateCompanionInput>(initialDraft);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [loaded, setLoaded] = useState(false);

  useEffect(() => {
    // Restore an unfinished draft from this tab.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setDraft(loadDraft());
    setLoaded(true);
  }, []);
  useEffect(() => {
    if (!loaded) return;
    try {
      sessionStorage.setItem(DRAFT_KEY, JSON.stringify(draft));
    } catch {}
  }, [draft, loaded]);
  useEffect(() => {
    window.scrollTo({ top: 0, behavior: "smooth" });
  }, [step]);

  const patch = (p: Partial<CreateCompanionInput>) => setDraft((d) => ({ ...d, ...p }));

  function validateStep(i: number) {
    const e: Record<string, string> = {};
    if (i === 0) {
      if (!draft.name.trim()) e.name = "Give her a name.";
      if (!(draft.age >= 18 && draft.age <= 120)) e.age = "Your companion must be at least 18.";
    }
    setErrors(e);
    return Object.keys(e).length === 0;
  }

  const next = () => validateStep(step) && setStep((s) => Math.min(s + 1, STEPS.length - 1));
  const back = () => setStep((s) => Math.max(s - 1, 0));

  async function create() {
    if (busy) return;
    setBusy(true);
    try {
      await api.companion.create(draft);
      try {
        sessionStorage.removeItem(DRAFT_KEY);
      } catch {}
      if (user) setSession(user, true);
      toast.success(`${draft.name} is here.`);
      router.replace("/app/chat");
    } catch (err) {
      if (err instanceof ApiError && err.code === "companion_exists") {
        if (user) setSession(user, true);
        router.replace("/app/chat");
        return;
      }
      if (err instanceof ApiError && err.fields) {
        setErrors(err.fields);
        setStep(Math.min(...Object.keys(err.fields).map(stepForField)));
        toast.error("Please fix the highlighted fields.");
      } else {
        toast.error(errorMessage(err));
      }
    } finally {
      setBusy(false);
    }
  }

  const traits = useMemo(() => traitSummary(draft.personality.traits), [draft.personality.traits]);

  if (!ready) {
    return (
      <div className="grid min-h-dvh place-items-center">
        <Skeleton className="h-96 w-full max-w-3xl rounded-3xl" />
      </div>
    );
  }

  const s = STEPS[step];
  const avatarFirst = step === 1 || step === 5;

  return (
    <div className="flex min-h-dvh flex-col">
      <header className="sticky top-0 z-30 border-b border-border bg-background/70 backdrop-blur-xl">
        <div className="mx-auto flex h-14 max-w-6xl items-center justify-between gap-4 px-5">
          <Logo href="/" />
          <ol className="hidden items-center gap-1 md:flex" aria-label="Steps">
            {STEPS.map((st, i) => (
              <li key={st.key} className="flex items-center gap-1">
                <button
                  type="button"
                  onClick={() => i < step && setStep(i)}
                  disabled={i > step}
                  aria-current={i === step ? "step" : undefined}
                  className={cn(
                    "flex items-center gap-2 rounded-full px-2.5 py-1 text-xs transition-colors",
                    i === step ? "bg-primary/15 text-foreground" : i < step ? "text-foreground/80 hover:bg-white/5" : "text-muted-foreground",
                  )}
                >
                  <span className={cn("grid size-4 place-items-center rounded-full text-[10px]", i < step ? "bg-primary text-primary-foreground" : "border border-current")}>
                    {i < step ? <Check className="size-2.5" /> : i + 1}
                  </span>
                  {st.title.replace("Who is she?", "Identity").replace("How should she spend her day?", "Her day")}
                </button>
                {i < STEPS.length - 1 && <span className="h-px w-4 bg-border" />}
              </li>
            ))}
          </ol>
          <Button variant="ghost" size="sm" onClick={() => void signOut().then(() => router.replace("/"))}>
            <LogOut /> Sign out
          </Button>
        </div>
        <div className="h-0.5 bg-border md:hidden">
          <div className="h-full bg-primary transition-all" style={{ width: `${((step + 1) / STEPS.length) * 100}%` }} />
        </div>
      </header>

      <main className="mx-auto w-full max-w-6xl flex-1 px-5 py-8 md:py-10">
        <div className="mb-8">
          <p className="text-xs tracking-[0.18em] text-primary uppercase">Step {step + 1} of {STEPS.length}</p>
          <h1 className="mt-2 font-display text-4xl md:text-5xl">{s.title}</h1>
          <p className="mt-2 text-muted-foreground">{s.sub}</p>
        </div>

        {step === 1 ? (
          // Avatar in the centre, controls on both sides.
          <div className="grid gap-6 lg:grid-cols-[300px_1fr_300px]">
            <div className="order-2 lg:order-1"><AppearanceEditor section="look" value={draft.appearance} onChange={(a) => patch({ appearance: a })} /></div>
            <div className="surface relative order-1 h-[440px] overflow-hidden lg:order-2 lg:h-[620px]">
              <CompanionAvatar appearance={draft.appearance} framing="bust" interactive />
              <p className="pointer-events-none absolute inset-x-0 bottom-3 text-center text-xs text-muted-foreground">Drag to rotate</p>
            </div>
            <div className="order-3"><AppearanceEditor section="style" value={draft.appearance} onChange={(a) => patch({ appearance: a })} /></div>
          </div>
        ) : (
          <div className={cn("grid gap-8 lg:grid-cols-[1fr_380px]", avatarFirst && "lg:grid-cols-[420px_1fr]")}>
            {avatarFirst && (
              <div className="surface relative h-[420px] overflow-hidden lg:sticky lg:top-24 lg:h-[560px]">
                <CompanionAvatar appearance={draft.appearance} framing="bust" />
              </div>
            )}
            <div className="min-w-0">
              {step === 0 && <IdentityEditor value={draft} onChange={(v) => patch(v)} errors={errors} />}
              {step === 2 && <PersonalityEditor value={draft.personality} onChange={(p) => patch({ personality: p })} errors={errors} />}
              {step === 3 && <RelationshipEditor value={draft.relationship} onChange={(r) => patch({ relationship: r })} />}
              {step === 4 && <PresetPicker value={draft.daily_rhythm} onChange={(d) => patch({ daily_rhythm: d })} />}
              {step === 5 && (
                <div className="grid gap-4">
                  <div className="surface p-6">
                    <div className="flex items-baseline justify-between gap-4">
                      <h2 className="font-display text-4xl">{draft.name || "Unnamed"}</h2>
                      <span className="text-sm text-muted-foreground">{draft.age}</span>
                    </div>
                    {(draft.occupation || draft.nationality) && (
                      <p className="mt-1 text-sm text-muted-foreground">{[draft.occupation, draft.nationality].filter(Boolean).join(" · ")}</p>
                    )}
                    {draft.biography && <p className="mt-4 text-sm leading-relaxed">{draft.biography}</p>}
                    {draft.interests.length > 0 && (
                      <div className="mt-4 flex flex-wrap gap-1.5">
                        {draft.interests.map((i) => <span key={i} className="rounded-full bg-white/5 px-2.5 py-1 text-xs">{i}</span>)}
                      </div>
                    )}
                  </div>
                  <div className="grid gap-4 sm:grid-cols-2">
                    <div className="surface p-5">
                      <p className="flex items-center gap-2 text-xs text-muted-foreground"><Sparkles className="size-3.5" /> Personality</p>
                      <p className="mt-2 text-sm">{traits.length ? traits.join(" · ") : "Balanced"}</p>
                      <p className="mt-1 text-xs text-muted-foreground">
                        {COMM_STYLES.find((c) => c.value === draft.personality.communication_style)?.label} style ·{" "}
                        {LANGUAGES.find((l) => l.value === draft.personality.language)?.label}
                        {draft.personality.pet_name && ` · calls you “${draft.personality.pet_name}”`}
                      </p>
                    </div>
                    <div className="surface p-5">
                      <p className="flex items-center gap-2 text-xs text-muted-foreground"><Heart className="size-3.5" /> Relationship</p>
                      <p className="mt-2 text-sm">{MODES.find((m) => m.value === draft.relationship.mode)?.label}</p>
                      <p className="mt-1 text-xs text-muted-foreground">
                        {PRESETS.find((p) => p.value === draft.daily_rhythm.style)?.title ?? "Always Around"} ·{" "}
                        {draft.daily_rhythm.proactive_enabled ? "may message you first" : "only replies when you message"}
                      </p>
                    </div>
                  </div>
                  <div className="flex items-start gap-3 rounded-xl border border-border bg-white/[0.02] p-4 text-sm text-muted-foreground">
                    <MessageCircle className="mt-0.5 size-4 shrink-0 text-primary" />
                    <p>
                      She&apos;ll be your one companion, with one conversation that never resets. You can change her look,
                      personality and preferences any time. She is an AI, not a real person.
                    </p>
                  </div>
                </div>
              )}
            </div>
            {!avatarFirst && (
              <div className="surface relative hidden h-[520px] overflow-hidden lg:sticky lg:top-24 lg:block">
                <CompanionAvatar appearance={draft.appearance} framing="bust" />
                {draft.name && <p className="absolute inset-x-0 bottom-5 text-center font-display text-3xl">{draft.name}</p>}
              </div>
            )}
          </div>
        )}
      </main>

      <footer className="sticky bottom-0 z-30 border-t border-border bg-background/80 backdrop-blur-xl">
        <div className="mx-auto flex h-16 max-w-6xl items-center justify-between px-5">
          <Button variant="ghost" onClick={back} disabled={step === 0 || busy}>
            <ArrowLeft /> Back
          </Button>
          {step < STEPS.length - 1 ? (
            <Button size="lg" className="h-10 px-5" onClick={next}>
              Continue <ArrowRight />
            </Button>
          ) : (
            <Button size="lg" className="h-10 px-5" onClick={create} disabled={busy}>
              {busy ? <Spinner /> : <Heart />} Create {draft.name || "her"}
            </Button>
          )}
        </div>
      </footer>
    </div>
  );
}
