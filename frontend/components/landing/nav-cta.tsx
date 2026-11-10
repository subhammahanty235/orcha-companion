"use client";

import Link from "next/link";
import { buttonVariants } from "@/components/ui/button";
import { useSession } from "@/hooks/use-session";
import { cn } from "@/lib/utils";

export function NavCta() {
  const { status, hasCompanion } = useSession();
  if (status === "authenticated") {
    return (
      <Link href={hasCompanion ? "/app/chat" : "/onboarding"} className={cn(buttonVariants({ size: "lg" }), "rounded-full px-4")}>
        {hasCompanion ? "Open app" : "Finish setup"}
      </Link>
    );
  }
  return (
    <div className="flex items-center gap-1.5">
      <Link href="/login" className={cn(buttonVariants({ variant: "ghost", size: "lg" }), "rounded-full px-4")}>
        Sign in
      </Link>
      <Link href="/register" className={cn(buttonVariants({ size: "lg" }), "rounded-full px-4")}>
        Get started
      </Link>
    </div>
  );
}
