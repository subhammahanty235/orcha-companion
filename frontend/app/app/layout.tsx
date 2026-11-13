"use client";

import { Menu } from "lucide-react";
import { usePathname } from "next/navigation";
import { useLayoutEffect, useState } from "react";
import { CompanionPanel } from "@/components/app-shell/companion-panel";
import { Sidebar } from "@/components/app-shell/sidebar";
import { Logo } from "@/components/brand/logo";
import { Button } from "@/components/ui/button";
import { Sheet, SheetContent, SheetTitle } from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { CompanionProvider, useCompanion } from "@/hooks/use-companion";
import { useGuard, useSession } from "@/hooks/use-session";

function PausedBanner() {
  const { user } = useSession();
  if (!user?.age_flagged_at) return null;
  return (
    <div role="alert" className="border-b border-amber-500/30 bg-amber-500/10 px-5 py-2.5 text-center text-sm text-amber-900 dark:text-amber-100">
      Chat is paused while we review the age on this account. This app is for adults (18+) only.
    </div>
  );
}

function LoadError() {
  const { error, companion, reload } = useCompanion();
  if (!error || companion) return null;
  return (
    <div role="alert" className="mx-5 mt-5 flex items-center justify-between gap-4 rounded-xl border border-destructive/30 bg-destructive/10 px-4 py-3 text-sm">
      <span>Couldn&apos;t load your companion: {error}</span>
      <Button size="sm" variant="outline" onClick={() => void reload()}>Try again</Button>
    </div>
  );
}

function Shell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  const [menuOpen, setMenuOpen] = useState(false);
  // Panels showing the companion live on the right on home and chat.
  const showPanel = pathname === "/app" || pathname === "/app/chat";
  // With cacheComponents, hidden routes stay mounted; close the menu when hidden.
  useLayoutEffect(() => () => setMenuOpen(false), []);

  return (
    <div className="flex h-dvh overflow-hidden">
      <aside className="hidden w-64 shrink-0 border-r border-sidebar-border bg-sidebar lg:block">
        <Sidebar />
      </aside>
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-14 shrink-0 items-center justify-between border-b border-border px-4 lg:hidden">
          <Button variant="ghost" size="icon" aria-label="Open menu" onClick={() => setMenuOpen(true)}>
            <Menu />
          </Button>
          <Logo href="/app" />
          <span className="w-8" />
        </header>
        <PausedBanner />
        <LoadError />
        <main className="min-h-0 flex-1 overflow-y-auto scrollbar-thin">{children}</main>
      </div>
      {showPanel && (
        <aside className="hidden w-[360px] shrink-0 overflow-y-auto border-l border-border scrollbar-thin xl:block">
          <CompanionPanel />
        </aside>
      )}
      <Sheet open={menuOpen} onOpenChange={setMenuOpen}>
        <SheetContent side="left" className="w-72 bg-sidebar p-0">
          <SheetTitle className="sr-only">Menu</SheetTitle>
          <Sidebar onNavigate={() => setMenuOpen(false)} />
        </SheetContent>
      </Sheet>
    </div>
  );
}

export default function AppLayout({ children }: LayoutProps<"/app">) {
  const { ready } = useGuard("required");
  if (!ready) {
    return (
      <div className="flex h-dvh">
        <div className="hidden w-64 border-r border-border p-4 lg:block">
          <Skeleton className="h-8 w-28" />
          <Skeleton className="mt-6 h-16 w-full rounded-2xl" />
          <div className="mt-6 grid gap-2">{Array.from({ length: 7 }, (_, i) => <Skeleton key={i} className="h-8 w-full" />)}</div>
        </div>
        <div className="flex-1 p-8"><Skeleton className="h-full w-full rounded-3xl" /></div>
      </div>
    );
  }
  return (
    <CompanionProvider>
      <Shell>{children}</Shell>
    </CompanionProvider>
  );
}
