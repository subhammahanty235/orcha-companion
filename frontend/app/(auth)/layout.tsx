import { Logo } from "@/components/brand/logo";

export default function AuthLayout({ children }: LayoutProps<"/">) {
  return (
    <div className="relative grid min-h-dvh lg:grid-cols-[1fr_1.05fr]">
      <div className="relative flex flex-col px-5 py-6 sm:px-10">
        <Logo />
        <main className="flex flex-1 items-center justify-center py-10">
          <div className="w-full max-w-sm">{children}</div>
        </main>
        <p className="text-xs text-muted-foreground">For adults 18+. Your companion is an AI, not a real person.</p>
      </div>
      <aside aria-hidden className="relative hidden overflow-hidden border-l border-border lg:block">
        <div className="glow-backdrop absolute inset-0" />
        <div className="absolute inset-0 bg-[radial-gradient(circle_at_50%_120%,color-mix(in_oklch,var(--glow-violet)_30%,transparent),transparent_60%)]" />
        <div className="relative flex h-full flex-col justify-end p-12">
          <p className="max-w-md font-display text-4xl leading-tight text-balance">
            One companion. One conversation that keeps going. The little things, remembered.
          </p>
          <p className="mt-4 max-w-sm text-sm text-muted-foreground">
            You can see, edit and delete everything she remembers, at any time.
          </p>
        </div>
      </aside>
    </div>
  );
}
