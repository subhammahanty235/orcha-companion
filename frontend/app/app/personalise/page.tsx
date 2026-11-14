"use client";

import { useRouter, useSearchParams } from "next/navigation";
import { Suspense, useEffect, useState } from "react";
import { toast } from "sonner";
import { CompanionAvatar } from "@/components/avatar/companion-avatar";
import { AppearanceEditor, PersonalityEditor, RelationshipEditor } from "@/components/companion/editors";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Spinner } from "@/components/ui-ext/field";
import { Page, PageHeader } from "@/components/ui-ext/page";
import { useCompanion } from "@/hooks/use-companion";
import { api, ApiError, errorMessage } from "@/lib/api";
import type { Appearance, Companion, Personality, Relationship } from "@/types";

type Tab = "appearance" | "personality" | "relationship";

function SaveBar({ dirty, busy, onSave, onReset }: { dirty: boolean; busy: boolean; onSave: () => void; onReset: () => void }) {
  return (
    <div className="sticky bottom-0 z-10 mt-8 flex items-center justify-end gap-2 border-t border-border bg-background/85 py-4 backdrop-blur-xl">
      {dirty && <span className="mr-auto text-xs text-muted-foreground">Unsaved changes</span>}
      <Button variant="ghost" onClick={onReset} disabled={!dirty || busy}>Reset</Button>
      <Button onClick={onSave} disabled={!dirty || busy}>{busy && <Spinner />} Save changes</Button>
    </div>
  );
}

function Editor({ companion }: { companion: Companion }) {
  const { setCompanion } = useCompanion();
  const params = useSearchParams();
  const router = useRouter();
  const tab = (["appearance", "personality", "relationship"].includes(params.get("tab") ?? "") ? params.get("tab") : "appearance") as Tab;
  const [appearance, setAppearance] = useState<Appearance>(companion.appearance);
  const [personality, setPersonality] = useState<Personality>(companion.personality);
  const [relationship, setRelationship] = useState<Relationship>(companion.relationship);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);

  const dirty = {
    appearance: JSON.stringify(appearance) !== JSON.stringify(companion.appearance),
    personality: JSON.stringify(personality) !== JSON.stringify(companion.personality),
    relationship: JSON.stringify(relationship) !== JSON.stringify(companion.relationship),
  };

  // She wears something other than the saved outfit today (daily look, an outfit asked for, her shower towel).
  const today = companion.today;
  const notSaved = !!today && (today.outfit !== companion.appearance.outfit || today.outfit_color.toLowerCase() !== companion.appearance.outfit_color.toLowerCase());

  async function resetLook() {
    setBusy(true);
    try {
      setCompanion(await api.companion.resetLook());
      toast.success("She's in her saved outfit for the rest of the day.");
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }

  async function save(which: Tab) {
    setBusy(true);
    setErrors({});
    try {
      const c =
        which === "appearance"
          ? await api.companion.updateAppearance(appearance)
          : which === "personality"
            ? await api.companion.updatePersonality(personality)
            : await api.companion.updateRelationship(relationship);
      setCompanion(c);
      toast.success("Saved. She'll be like this from her next message.");
    } catch (e) {
      if (e instanceof ApiError && e.fields) setErrors(e.fields);
      toast.error(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Tabs value={tab} onValueChange={(v) => router.replace(`/app/personalise?tab=${v}`, { scroll: false })} className="mt-8">
      <TabsList>
        <TabsTrigger value="appearance">Appearance</TabsTrigger>
        <TabsTrigger value="personality">Personality</TabsTrigger>
        <TabsTrigger value="relationship">Relationship</TabsTrigger>
      </TabsList>
      <TabsContent value="appearance" className="mt-6">
        <div className="grid gap-6 lg:grid-cols-[1fr_320px]">
          <div className="surface relative h-[460px] overflow-hidden lg:sticky lg:top-6 lg:h-[600px]">
            <CompanionAvatar appearance={appearance} framing="bust" interactive />
          </div>
          <div className="grid content-start gap-6">
            {notSaved && (
              <div className="flex items-center justify-between gap-3 rounded-sm border border-border p-4">
                <p className="text-xs text-muted-foreground">
                  {companion.today?.source === "asked"
                    ? "Today she's wearing what you asked for in chat."
                    : companion.today?.source === "shower"
                      ? "She's just out of her morning shower."
                      : "Today she picked her own outfit (New look every day)."}{" "}
                  This puts her in the outfit saved here for the rest of the day.
                </p>
                <Button size="sm" variant="outline" className="shrink-0" onClick={() => void resetLook()} disabled={busy}>Wear saved outfit</Button>
              </div>
            )}
            <AppearanceEditor value={appearance} onChange={setAppearance} />
          </div>
        </div>
        <SaveBar dirty={dirty.appearance} busy={busy} onSave={() => void save("appearance")} onReset={() => setAppearance(companion.appearance)} />
      </TabsContent>
      <TabsContent value="personality" className="mt-6">
        <PersonalityEditor value={personality} onChange={setPersonality} errors={errors} />
        <SaveBar dirty={dirty.personality} busy={busy} onSave={() => void save("personality")} onReset={() => setPersonality(companion.personality)} />
      </TabsContent>
      <TabsContent value="relationship" className="mt-6">
        <RelationshipEditor value={relationship} onChange={setRelationship} />
        <p className="mt-6 text-sm text-muted-foreground">
          Her routine, and whether she messages you first, is in <a href="/app/rhythm" className="text-foreground underline-offset-4 hover:underline">Her Daily Rhythm</a>.
        </p>
        <SaveBar dirty={dirty.relationship} busy={busy} onSave={() => void save("relationship")} onReset={() => setRelationship(companion.relationship)} />
      </TabsContent>
    </Tabs>
  );
}

export default function PersonalisePage() {
  const { companion } = useCompanion();
  const [key, setKey] = useState(0);
  // Re-seed the editor if the companion is reloaded from elsewhere.
  // eslint-disable-next-line react-hooks/set-state-in-effect
  useEffect(() => setKey((k) => k + 1), [companion?.id]);
  return (
    <Page className="max-w-5xl">
      <PageHeader title="Personalisation" description="Change how she looks, who she is and the kind of relationship you share." />
      {companion ? (
        <Suspense fallback={<Skeleton className="mt-8 h-96 rounded-3xl" />}>
          <Editor key={key} companion={companion} />
        </Suspense>
      ) : (
        <Skeleton className="mt-8 h-96 rounded-3xl" />
      )}
    </Page>
  );
}
