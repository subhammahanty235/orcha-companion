"use client";

import { LogOut } from "lucide-react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { AvatarBadge } from "@/components/avatar/companion-avatar";
import { Logo } from "@/components/brand/logo";
import { Skeleton } from "@/components/ui/skeleton";
import { useCompanion } from "@/hooks/use-companion";
import { useSession } from "@/hooks/use-session";
import { ThemeSwitch } from "@/components/theme/theme";
import { cn } from "@/lib/utils";
import { NAV, isActive } from "./nav";
import { todaysAppearance } from "@/lib/look";

export function Sidebar({ onNavigate }: { onNavigate?: () => void }) {
  const pathname = usePathname();
  const router = useRouter();
  const { user, signOut } = useSession();
  const { companion, availability, availabilityLabel, asleep } = useCompanion();

  return (
    <div className="flex h-full flex-col gap-6 p-4">
      <Logo href="/app" className="px-2 pt-1" />
      <Link
        href="/app/profile"
        onClick={onNavigate}
        className="flex items-center gap-3 rounded-sm border border-border bg-card p-3 transition-colors hover:bg-muted"
      >
        {companion ? (
          <>
            <AvatarBadge appearance={todaysAppearance(companion, asleep)} name={companion.name} size={40} status={availability} />
            <div className="min-w-0">
              <p className="truncate font-medium">{companion.name}</p>
              <p className="truncate text-xs text-muted-foreground">{availabilityLabel}</p>
            </div>
          </>
        ) : (
          <>
            <Skeleton className="size-10 rounded-full" />
            <div className="grid flex-1 gap-1.5">
              <Skeleton className="h-3.5 w-20" />
              <Skeleton className="h-3 w-14" />
            </div>
          </>
        )}
      </Link>
      <nav aria-label="App" className="grid gap-0.5">
        {NAV.map(({ href, label, icon: Icon }) => {
          const active = isActive(pathname, href);
          return (
            <Link
              key={href}
              href={href}
              onClick={onNavigate}
              aria-current={active ? "page" : undefined}
              className={cn(
                "flex h-9 items-center gap-3 rounded-lg px-3 text-sm transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring",
                active ? "bg-sidebar-accent text-foreground" : "text-muted-foreground hover:bg-muted hover:text-foreground",
              )}
            >
              <Icon className={cn("size-4", active && "text-primary")} />
              {label}
            </Link>
          );
        })}
      </nav>
      <div className="mt-auto grid gap-2 border-t border-border pt-4">
        <ThemeSwitch compact className="mx-2 w-fit" />
        <p className="truncate px-2 text-xs text-muted-foreground">{user?.email}</p>
        <button
          type="button"
          onClick={() => void signOut().then(() => router.replace("/"))}
          className="flex h-9 items-center gap-3 rounded-lg px-3 text-sm text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
        >
          <LogOut className="size-4" /> Sign out
        </button>
      </div>
    </div>
  );
}
