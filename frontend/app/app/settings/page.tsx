"use client";

import { ChevronRight, Download, LogOut, MoonStar, Trash2 } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useLayoutEffect, useState } from "react";
import { toast } from "sonner";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { Field, Spinner } from "@/components/ui-ext/field";
import { Page, PageHeader, Panel } from "@/components/ui-ext/page";
import { ThemeSwitch } from "@/components/theme/theme";
import { useCompanion } from "@/hooks/use-companion";
import { useSession } from "@/hooks/use-session";
import { api, errorMessage } from "@/lib/api";
import { timezones } from "@/lib/options";
import type { Settings } from "@/types";

const selectClass =
  "h-12 w-full rounded-sm border border-input bg-card px-4 text-base outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/20";

export default function SettingsPage() {
  const router = useRouter();
  const { signOut, refresh } = useSession();
  const { companion } = useCompanion();
  const name = companion?.name ?? "your companion";
  const [settings, setSettings] = useState<Settings | null>(null);
  const [displayName, setDisplayName] = useState("");
  const [busy, setBusy] = useState<string | null>(null);
  const [clearOpen, setClearOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [password, setPassword] = useState("");
  const [deleteError, setDeleteError] = useState("");

  useEffect(() => {
    api.settings.get().then((s) => { setSettings(s); setDisplayName(s.display_name); }).catch((e) => toast.error(errorMessage(e)));
  }, []);
  useLayoutEffect(() => () => { setClearOpen(false); setDeleteOpen(false); }, []);

  async function saveAccount(patch: Partial<Pick<Settings, "display_name" | "timezone" | "training_consent">>, label: string) {
    setBusy(label);
    try {
      const s = await api.settings.update(patch);
      setSettings(s);
      void refresh();
      toast.success("Saved");
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setBusy(null);
    }
  }

  async function clearConversation() {
    setBusy("clear");
    try {
      await api.conversation.clear();
      toast.success("Conversation cleared");
      setClearOpen(false);
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setBusy(null);
    }
  }

  async function deleteAccount() {
    setBusy("delete");
    setDeleteError("");
    try {
      await api.settings.deleteAccount(password);
      await signOut().catch(() => {});
      toast.success("Your account and all its data have been deleted.");
      router.replace("/");
    } catch (e) {
      setDeleteError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  }

  if (!settings) {
    return <Page><Skeleton className="h-12 w-48" /><div className="mt-8 grid gap-4">{[1, 2, 3].map((i) => <Skeleton key={i} className="h-48 rounded-2xl" />)}</div></Page>;
  }

  return (
    <Page>
      <PageHeader title="Settings" />
      <div className="mt-8 grid gap-5">
        <Panel title="Account">
          <div className="grid gap-4 sm:grid-cols-2">
            <Field id="email" label="Email"><Input id="email" value={settings.email} disabled /></Field>
            <Field id="display" label="What she calls you">
              <div className="flex gap-2">
                <Input id="display" value={displayName} maxLength={40} onChange={(e) => setDisplayName(e.target.value)} />
                <Button variant="outline" disabled={displayName === settings.display_name || busy === "name"} onClick={() => void saveAccount({ display_name: displayName }, "name")}>
                  {busy === "name" && <Spinner />} Save
                </Button>
              </div>
            </Field>
            <Field id="tz" label="Time zone">
              <select id="tz" className={selectClass} value={settings.timezone} onChange={(e) => void saveAccount({ timezone: e.target.value }, "tz")}>
                {timezones().map((z) => <option key={z} value={z}>{z.replaceAll("_", " ")}</option>)}
              </select>
            </Field>
          </div>
        </Panel>

        <Link href="/app/rhythm" id="proactive" className="surface group flex scroll-mt-6 items-center gap-4 p-5 transition-colors hover:bg-muted md:p-6">
          <MoonStar className="size-5 shrink-0 text-primary" />
          <span className="min-w-0 flex-1">
            <span className="block font-medium">Her Daily Rhythm</span>
            <span className="mt-1 block text-sm text-muted-foreground">Her routine, breaks and sleep, messages from her and quiet hours.</span>
          </span>
          <ChevronRight className="size-4 text-muted-foreground transition-transform group-hover:translate-x-0.5" />
        </Link>

        <Panel title="Appearance" description="Light, dark, or follow your device.">
          <ThemeSwitch />
        </Panel>

        <Panel title="Privacy & data">
          <div className="grid gap-5">
            <label className="flex items-start justify-between gap-4">
              <span>
                <span className="block text-sm font-medium">Help improve the model</span>
                <span className="mt-1 block text-xs text-muted-foreground">
                  Off by default. When on, your conversations may be used to improve our AI models. Turning it off stops any future use.
                </span>
              </span>
              <Switch
                checked={settings.training_consent}
                disabled={busy === "consent"}
                onCheckedChange={(v) => void saveAccount({ training_consent: v }, "consent")}
                aria-label="Allow conversations to be used for training"
              />
            </label>
            <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border pt-5">
              <div>
                <p className="text-sm font-medium">Download your data</p>
                <p className="text-xs text-muted-foreground">Your account, companion, memories and every message, as JSON.</p>
              </div>
              <a href="/api/account/export" download className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-border px-2.5 text-sm hover:bg-muted">
                <Download className="size-4" /> Export
              </a>
            </div>
            <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border pt-5">
              <div>
                <p className="text-sm font-medium">Clear conversation</p>
                <p className="text-xs text-muted-foreground">Delete every message. {name} stays, and so do her memories (clear those on the Memories page).</p>
              </div>
              <Button variant="outline" onClick={() => setClearOpen(true)}><Trash2 /> Clear</Button>
            </div>
          </div>
        </Panel>

        <Panel title="Session">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <p className="text-sm text-muted-foreground">Signed in as {settings.email}</p>
            <Button variant="outline" onClick={() => void signOut().then(() => router.replace("/"))}><LogOut /> Sign out</Button>
          </div>
        </Panel>

        <section className="rounded-2xl border border-destructive/30 bg-destructive/[0.04] p-5 md:p-6">
          <h2 className="font-medium text-destructive">Delete account</h2>
          <p className="mt-1 text-sm text-muted-foreground">
            Permanently delete your account, {name}, your conversation and all memories. This can&apos;t be undone.
          </p>
          <Button variant="destructive" className="mt-4" onClick={() => { setPassword(""); setDeleteError(""); setDeleteOpen(true); }}>
            Delete my account
          </Button>
        </section>
      </div>

      <AlertDialog open={clearOpen} onOpenChange={setClearOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Clear the whole conversation?</AlertDialogTitle>
            <AlertDialogDescription>Every message will be deleted. This can&apos;t be undone.</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction variant="destructive" disabled={busy === "clear"} onClick={() => void clearConversation()}>Clear messages</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <Dialog open={deleteOpen} onOpenChange={setDeleteOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Delete your account?</DialogTitle>
            <DialogDescription>Enter your password to confirm. Everything will be deleted immediately.</DialogDescription>
          </DialogHeader>
          <form
            onSubmit={(e) => {
              e.preventDefault();
              void deleteAccount();
            }}
          >
            <Field id="confirm-password" label="Password" error={deleteError}>
              <Input id="confirm-password" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} aria-invalid={!!deleteError} />
            </Field>
            <DialogFooter className="mt-5">
              <Button type="button" variant="ghost" onClick={() => setDeleteOpen(false)}>Cancel</Button>
              <Button type="submit" variant="destructive" disabled={!password || busy === "delete"}>
                {busy === "delete" && <Spinner />} Delete everything
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </Page>
  );
}
