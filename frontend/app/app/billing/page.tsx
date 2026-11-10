"use client";

import { Check, CreditCard } from "lucide-react";
import { useSearchParams } from "next/navigation";
import { Suspense, useEffect, useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Spinner } from "@/components/ui-ext/field";
import { Page, PageHeader } from "@/components/ui-ext/page";
import { api, errorMessage } from "@/lib/api";
import { cn } from "@/lib/utils";
import type { Billing } from "@/types";

function CheckoutStatus() {
  const status = useSearchParams().get("status");
  useEffect(() => {
    if (status === "success") toast.success("Thanks! Your subscription will activate in a moment.");
    if (status === "cancelled") toast("Checkout cancelled.");
  }, [status]);
  return null;
}

export default function BillingPage() {
  const [billing, setBilling] = useState<Billing | null>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    api.billing.get().then(setBilling).catch((e) => toast.error(errorMessage(e)));
  }, []);

  async function upgrade() {
    setBusy(true);
    try {
      const { url } = await api.billing.checkout();
      window.location.assign(url);
    } catch (e) {
      toast.error(errorMessage(e));
      setBusy(false);
    }
  }

  const premium = billing?.plan === "premium";
  return (
    <Page>
      <Suspense fallback={null}><CheckoutStatus /></Suspense>
      <PageHeader title="Subscription" description="Your plan and billing." />
      {!billing ? (
        <div className="mt-8 grid gap-4 md:grid-cols-2"><Skeleton className="h-72 rounded-2xl" /><Skeleton className="h-72 rounded-2xl" /></div>
      ) : (
        <>
          <p className="mt-8 flex items-center gap-2 text-sm">
            <CreditCard className="size-4 text-primary" /> Current plan: <span className="font-medium capitalize">{billing.plan}</span>
            {billing.current_period_end && <span className="text-muted-foreground">· renews {new Date(billing.current_period_end).toLocaleDateString()}</span>}
          </p>
          <div className="mt-6 grid gap-4 md:grid-cols-2">
            <div className={cn("surface p-6", !premium && "border-primary/40")}>
              <div className="flex items-center justify-between">
                <h2 className="font-medium">Free</h2>
                {!premium && <span className="rounded-full bg-primary/15 px-2 py-0.5 text-xs text-primary">Current</span>}
              </div>
              <p className="mt-2 font-display text-4xl">$0</p>
              <ul className="mt-5 space-y-2 text-sm text-muted-foreground">
                {["Your own companion", "One continuous conversation", "Memories you control", "3D customisation"].map((f) => (
                  <li key={f} className="flex gap-2"><Check className="size-4 text-primary" />{f}</li>
                ))}
              </ul>
            </div>
            <div className={cn("surface relative overflow-hidden p-6", premium && "border-primary/40")}>
              <div aria-hidden className="absolute -top-16 -right-16 size-48 rounded-full bg-primary/15 blur-3xl" />
              <div className="flex items-center justify-between">
                <h2 className="font-medium">Premium</h2>
                {premium && <span className="rounded-full bg-primary/15 px-2 py-0.5 text-xs text-primary">Current</span>}
              </div>
              <p className="mt-2 font-display text-4xl">Coming soon</p>
              <ul className="mt-5 space-y-2 text-sm text-muted-foreground">
                {["Longer memory and context", "More messages she starts", "Priority replies"].map((f) => (
                  <li key={f} className="flex gap-2"><Check className="size-4 text-primary" />{f}</li>
                ))}
              </ul>
              {!premium && (
                <div className="relative mt-6">
                  <Button onClick={() => void upgrade()} disabled={!billing.checkout_available || busy}>
                    {busy && <Spinner />} Upgrade
                  </Button>
                  {!billing.checkout_available && (
                    <p className="mt-2 text-xs text-muted-foreground">Payments aren&apos;t set up on this server yet.</p>
                  )}
                </div>
              )}
            </div>
          </div>
        </>
      )}
    </Page>
  );
}
