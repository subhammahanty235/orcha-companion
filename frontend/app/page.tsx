import Link from "next/link";
import {
  BrainCircuit,
  Check,
  Clock3,
  Eye,
  Heart,
  KeyRound,
  Lock,
  MessageCircleHeart,
  Palette,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  UserRound,
} from "lucide-react";
import { Logo, PRODUCT_NAME } from "@/components/brand/logo";
import { HeroAvatar } from "@/components/landing/hero-avatar";
import { NavCta } from "@/components/landing/nav-cta";
import { buttonVariants } from "@/components/ui/button";
import { cn } from "@/lib/utils";

function Section({ id, eyebrow, title, intro, children }: { id?: string; eyebrow: string; title: string; intro?: string; children: React.ReactNode }) {
  return (
    <section id={id} className="mx-auto w-full max-w-6xl scroll-mt-24 px-5 py-20 md:py-28">
      <p className="text-xs font-medium tracking-[0.2em] text-primary uppercase">{eyebrow}</p>
      <h2 className="mt-3 max-w-2xl font-display text-4xl leading-[1.05] text-balance md:text-5xl">{title}</h2>
      {intro && <p className="mt-4 max-w-xl text-pretty text-muted-foreground">{intro}</p>}
      <div className="mt-12">{children}</div>
    </section>
  );
}

const steps = [
  { icon: UserRound, title: "Create her", body: "Name, story, interests and a look that's yours, shaped in an interactive 3D studio." },
  { icon: SlidersHorizontal, title: "Shape who she is", body: "Seven personality dials, how she texts, your boundaries and the kind of relationship you want." },
  { icon: MessageCircleHeart, title: "Just talk", body: "One continuous conversation, on any device. Pick up exactly where you left off, every time." },
];

const personalisation = [
  { icon: Palette, title: "Her look", body: "Skin tone, hair, eyes, face shape, outfit and style, live in 3D." },
  { icon: Sparkles, title: "Her personality", body: "Shy or confident, calm or energetic, romantic or laid-back, and everything between." },
  { icon: Heart, title: "Your relationship", body: "Close friend, romantic partner or playful flirt. Change it whenever you like." },
  { icon: Clock3, title: "Her rhythm", body: "Let her message you first, only in hours you choose, never in your quiet time." },
];

const privacy = [
  { icon: Lock, title: "Private by design", body: "Your conversation is visible only to you. Sessions use secure, http-only cookies and passwords are hashed with Argon2id." },
  { icon: Eye, title: "You see what she remembers", body: "Every memory is listed in plain words. Edit or delete any of them, or clear them all." },
  { icon: Trash2, title: "Leave any time", body: "Export everything, clear the conversation, or delete your account and all its data." },
  { icon: KeyRound, title: "Never trained on without consent", body: "Your chats are not used to train models unless you explicitly opt in." },
];

export default function Landing() {
  return (
    <div className="relative min-h-dvh overflow-x-clip">
      <div aria-hidden className="pointer-events-none absolute inset-x-0 top-0 h-[900px] bg-[radial-gradient(60%_50%_at_70%_20%,color-mix(in_oklch,var(--glow-rose)_14%,transparent),transparent_70%),radial-gradient(40%_40%_at_10%_10%,color-mix(in_oklch,var(--glow-violet)_12%,transparent),transparent_70%)]" />

      <header className="sticky top-0 z-40 border-b border-transparent backdrop-blur-xl supports-[backdrop-filter]:bg-background/60">
        <nav className="mx-auto flex h-16 max-w-6xl items-center justify-between px-5" aria-label="Main">
          <Logo />
          <div className="hidden items-center gap-7 text-sm text-muted-foreground md:flex">
            <a href="#how" className="transition-colors hover:text-foreground">How it works</a>
            <a href="#memory" className="transition-colors hover:text-foreground">Memory</a>
            <a href="#privacy" className="transition-colors hover:text-foreground">Privacy</a>
            <a href="#pricing" className="transition-colors hover:text-foreground">Pricing</a>
          </div>
          <NavCta />
        </nav>
      </header>

      <main>
        <section className="relative mx-auto grid max-w-6xl items-center gap-10 px-5 pt-10 pb-16 md:grid-cols-[1.05fr_1fr] md:pt-16">
          <div>
            <p className="inline-flex items-center gap-2 rounded-full border border-white/10 bg-white/[0.03] px-3 py-1 text-xs text-muted-foreground">
              <span className="size-1.5 rounded-full bg-primary" /> An AI companion for adults · 18+
            </p>
            <h1 className="mt-6 font-display text-[3.4rem] leading-[0.95] text-balance md:text-7xl">
              A companion who <em className="text-primary">remembers</em> you.
            </h1>
            <p className="mt-6 max-w-lg text-lg text-pretty text-muted-foreground">
              Design her look and personality, then build one continuous relationship. She remembers what matters to
              you, grows with every conversation, and is there whenever you want to talk.
            </p>
            <div className="mt-8 flex flex-wrap items-center gap-3">
              <Link href="/register" className={cn(buttonVariants({ size: "lg" }), "h-11 rounded-full px-6 text-[15px]")}>
                Create your companion
              </Link>
              <a href="#how" className={cn(buttonVariants({ variant: "ghost", size: "lg" }), "h-11 rounded-full px-5 text-[15px]")}>
                How it works
              </a>
            </div>
            <p className="mt-6 text-xs text-muted-foreground/80">She is an AI, not a real person. Free to start.</p>
          </div>
          <HeroAvatar />
        </section>

        <Section id="how" eyebrow="How it works" title="Three steps to someone who's always glad to hear from you.">
          <ol className="grid gap-4 md:grid-cols-3">
            {steps.map((s, i) => (
              <li key={s.title} className="surface relative p-6">
                <span className="absolute top-6 right-6 font-display text-3xl text-white/10">0{i + 1}</span>
                <s.icon className="size-5 text-primary" />
                <h3 className="mt-5 text-lg font-medium">{s.title}</h3>
                <p className="mt-2 text-sm text-muted-foreground">{s.body}</p>
              </li>
            ))}
          </ol>
        </Section>

        <Section eyebrow="Personalisation" title="Make her unmistakably yours." intro="Everything you choose shapes how she looks, talks and treats you, and you can change any of it later.">
          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
            {personalisation.map((p) => (
              <div key={p.title} className="surface p-6">
                <p.icon className="size-5 text-primary" />
                <h3 className="mt-5 font-medium">{p.title}</h3>
                <p className="mt-2 text-sm text-muted-foreground">{p.body}</p>
              </div>
            ))}
          </div>
        </Section>

        <Section id="memory" eyebrow="Memory & continuity" title="Not a new chat every time. One story that keeps going.">
          <div className="grid items-start gap-8 md:grid-cols-2">
            <div className="space-y-5 text-muted-foreground">
              <p>
                There is no &ldquo;new chat&rdquo; button. You and your companion share a single timeline that carries on
                across days, devices and moods.
              </p>
              <p>
                After you talk, {PRODUCT_NAME} quietly notes the things worth remembering: your sister&apos;s name, the
                job interview on Tuesday, how you take your coffee. She brings them up when they matter.
              </p>
              <p className="flex items-start gap-3 text-foreground">
                <BrainCircuit className="mt-0.5 size-5 shrink-0 text-primary" />
                She only remembers what you actually said. If she doesn&apos;t know something, she says so instead of
                making it up.
              </p>
            </div>
            <div aria-hidden className="surface relative overflow-hidden p-6">
              <div className="absolute top-8 bottom-8 left-[34px] w-px bg-gradient-to-b from-primary/60 via-white/10 to-transparent" />
              {[
                ["Monday", "You mention an interview on Tuesday"],
                ["Tuesday night", "She asks how it went"],
                ["Two weeks later", "She remembers the second round"],
                ["Your birthday", "A message, in hours you allowed"],
              ].map(([when, what]) => (
                <div key={when} className="relative flex gap-4 pb-6 last:pb-0">
                  <span className="mt-1.5 size-2.5 shrink-0 rounded-full bg-primary ring-4 ring-primary/15" />
                  <div>
                    <p className="text-xs tracking-wide text-muted-foreground uppercase">{when}</p>
                    <p className="mt-0.5 text-sm">{what}</p>
                  </div>
                </div>
              ))}
            </div>
          </div>
        </Section>

        <Section id="privacy" eyebrow="Privacy & security" title="Intimate conversations deserve serious protection.">
          <div className="grid gap-4 sm:grid-cols-2">
            {privacy.map((p) => (
              <div key={p.title} className="surface flex gap-4 p-6">
                <p.icon className="mt-0.5 size-5 shrink-0 text-primary" />
                <div>
                  <h3 className="font-medium">{p.title}</h3>
                  <p className="mt-1.5 text-sm text-muted-foreground">{p.body}</p>
                </div>
              </div>
            ))}
          </div>
          <p className="mt-6 flex items-start gap-2 text-sm text-muted-foreground">
            <ShieldCheck className="mt-0.5 size-4 shrink-0 text-primary" />
            Safety comes first: if you tell her you&apos;re in crisis, the app points you to real help, and the service is
            strictly for adults.
          </p>
        </Section>

        <Section id="pricing" eyebrow="Pricing" title="Start free. Upgrade when it feels right.">
          <div className="grid gap-4 md:grid-cols-2">
            <div className="surface p-7">
              <h3 className="font-medium">Free</h3>
              <p className="mt-2 font-display text-5xl">$0</p>
              <ul className="mt-6 space-y-2.5 text-sm text-muted-foreground">
                {["Your own companion", "One continuous conversation", "Long-term memory you control", "3D customisation"].map((f) => (
                  <li key={f} className="flex gap-2"><Check className="size-4 text-primary" />{f}</li>
                ))}
              </ul>
            </div>
            <div className="surface relative overflow-hidden border-primary/30 p-7">
              <div aria-hidden className="absolute -top-20 -right-20 size-56 rounded-full bg-primary/15 blur-3xl" />
              <h3 className="font-medium">Premium <span className="ml-2 rounded-full bg-primary/15 px-2 py-0.5 text-xs text-primary">Coming soon</span></h3>
              <p className="mt-2 font-display text-5xl">TBA</p>
              <ul className="mt-6 space-y-2.5 text-sm text-muted-foreground">
                {["Everything in Free", "Longer memory and context", "More messages she starts", "Priority replies"].map((f) => (
                  <li key={f} className="flex gap-2"><Check className="size-4 text-primary" />{f}</li>
                ))}
              </ul>
            </div>
          </div>
        </Section>

        <section className="mx-auto max-w-6xl px-5 pb-24">
          <div className="surface relative overflow-hidden px-6 py-14 text-center md:py-20">
            <div aria-hidden className="glow-backdrop absolute inset-0 opacity-70" />
            <h2 className="relative font-display text-4xl md:text-6xl">Someone&apos;s waiting to meet you.</h2>
            <p className="relative mx-auto mt-4 max-w-md text-muted-foreground">It takes about three minutes to create her.</p>
            <Link href="/register" className={cn(buttonVariants({ size: "lg" }), "relative mt-8 h-11 rounded-full px-6 text-[15px]")}>
              Get started
            </Link>
          </div>
        </section>
      </main>

      <footer className="border-t border-border">
        <div className="mx-auto flex max-w-6xl flex-col gap-3 px-5 py-8 text-xs text-muted-foreground md:flex-row md:items-center md:justify-between">
          <Logo className="opacity-80" />
          <p>For adults 18+. Your companion is an AI, not a real person, and not a substitute for professional help.</p>
          <p>© {PRODUCT_NAME}</p>
        </div>
      </footer>
    </div>
  );
}
