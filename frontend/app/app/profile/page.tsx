"use client";

import { Pencil } from "lucide-react";
import Link from "next/link";
import { useEffect, useState } from "react";
import { toast } from "sonner";
import { CompanionAvatar } from "@/components/avatar/companion-avatar";
import { IdentityEditor } from "@/components/companion/editors";
import { Button, buttonVariants } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Spinner } from "@/components/ui-ext/field";
import { Page, Panel } from "@/components/ui-ext/page";
import { useCompanion } from "@/hooks/use-companion";
import { api, ApiError, errorMessage } from "@/lib/api";
import { COMM_STYLES, LANGUAGES, MODES, TRAITS } from "@/lib/options";
import { cn } from "@/lib/utils";
import type { Identity } from "@/types";
import { todaysAppearance } from "@/lib/look";

export default function ProfilePage() {
  const { companion, setCompanion, asleep } = useCompanion();
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState<Identity | null>(null);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (companion && !editing) {
      // eslint-disable-next-line react-hooks/set-state-in-effect
      setDraft({ name: companion.name, age: companion.age, biography: companion.biography, nationality: companion.nationality, occupation: companion.occupation, interests: companion.interests });
    }
  }, [companion, editing]);

  if (!companion || !draft) {
    return <Page><Skeleton className="h-[520px] rounded-3xl" /></Page>;
  }

  async function save() {
    if (!draft) return;
    setBusy(true);
    setErrors({});
    try {
      setCompanion(await api.companion.updateIdentity(draft));
      setEditing(false);
      toast.success("Profile saved");
    } catch (e) {
      if (e instanceof ApiError && e.fields) setErrors(e.fields);
      else toast.error(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }

  const p = companion.personality;
  return (
    <Page className="max-w-5xl">
      <div className="grid gap-6 md:grid-cols-[340px_1fr]">
        <div className="surface relative h-[420px] overflow-hidden md:sticky md:top-6">
          <CompanionAvatar appearance={todaysAppearance(companion, asleep)} framing="bust" interactive live />
        </div>
        <div className="grid content-start gap-5">
          {editing ? (
            <Panel title="Edit profile">
              <IdentityEditor value={draft} onChange={setDraft} errors={errors} />
              <div className="mt-6 flex justify-end gap-2">
                <Button variant="ghost" onClick={() => setEditing(false)}>Cancel</Button>
                <Button onClick={() => void save()} disabled={busy}>{busy && <Spinner />} Save</Button>
              </div>
            </Panel>
          ) : (
            <Panel>
              <div className="flex items-start justify-between gap-4">
                <div>
                  <h1 className="font-display text-5xl">{companion.name}</h1>
                  <p className="mt-1 text-sm text-muted-foreground">
                    {[`${companion.age}`, companion.occupation, companion.nationality].filter(Boolean).join(" · ")}
                  </p>
                </div>
                <Button variant="outline" size="sm" onClick={() => setEditing(true)}><Pencil /> Edit</Button>
              </div>
              {companion.biography && <p className="mt-5 leading-relaxed">{companion.biography}</p>}
              {companion.interests.length > 0 && (
                <div className="mt-5 flex flex-wrap gap-1.5">
                  {companion.interests.map((i) => <span key={i} className="rounded-full bg-muted px-2.5 py-1 text-xs">{i}</span>)}
                </div>
              )}
              <p className="mt-5 text-xs text-muted-foreground">Together since {new Date(companion.created_at).toLocaleDateString([], { dateStyle: "long" })}</p>
            </Panel>
          )}
          <Panel title="Personality" description={p.custom_description || undefined}>
            <div className="grid gap-3">
              {TRAITS.map((t) => (
                <div key={t.key} className="grid grid-cols-[96px_1fr_96px] items-center gap-3 text-xs text-muted-foreground">
                  <span>{t.low}</span>
                  <div className="relative h-1 rounded-full bg-muted">
                    <span className="absolute top-1/2 size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-primary" style={{ left: `${p.traits[t.key]}%` }} />
                  </div>
                  <span className="text-right">{t.high}</span>
                </div>
              ))}
            </div>
            <p className="mt-5 text-sm text-muted-foreground">
              {MODES.find((m) => m.value === companion.relationship.mode)?.label} ·{" "}
              {COMM_STYLES.find((c) => c.value === p.communication_style)?.label} style ·{" "}
              {LANGUAGES.find((l) => l.value === p.language)?.label}
              {p.pet_name && ` · calls you “${p.pet_name}”`}
            </p>
            <Link href="/app/personalise?tab=personality" className={cn(buttonVariants({ variant: "outline", size: "sm" }), "mt-5")}>Adjust personality</Link>
          </Panel>
        </div>
      </div>
    </Page>
  );
}
