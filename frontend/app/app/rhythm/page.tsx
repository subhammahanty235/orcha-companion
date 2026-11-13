"use client";

import { Bell, Brain, Eye, MessageCircleOff, Pause, Play, RotateCcw, Trash2 } from "lucide-react";
import { useCallback, useEffect, useLayoutEffect, useState, type ReactNode } from "react";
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
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { HourSelect, RoutinePreview, Segmented, TimeSelect, clockLabel, hourName, selectClass } from "@/components/rhythm/controls";
import { Field, Spinner } from "@/components/ui-ext/field";
import { Page, PageHeader } from "@/components/ui-ext/page";
import { useCompanion } from "@/hooks/use-companion";
import { api, ApiError, errorMessage, type RhythmPatch } from "@/lib/api";
import { notificationsEnabled, notificationsSupported, setNotifications } from "@/lib/notify";
import { timezones } from "@/lib/options";
import { timeOf } from "@/lib/presence";
import { cn } from "@/lib/utils";
import type { DailyRhythm, ProactiveKind } from "@/types";

const KINDS: { key: ProactiveKind; label: string; hint: string }[] = [
  { key: "morning", label: "Morning messages", hint: "A good morning, early in your day." },
  { key: "birthday", label: "Birthday wishes", hint: "On your birthday, from your account." },
  { key: "follow_up", label: "Important event follow-ups", hint: "Asking how the interview or trip went." },
  { key: "check_in", label: "Contextual check-ins", hint: "When you've been away a while." },
  { key: "memory", label: "Shared memory references", hint: "Bringing up something you two shared." },
];

function Section({ id, title, description, children }: { id: string; title: string; description?: string; children: ReactNode }) {
  return (
    <section id={id} aria-labelledby={`${id}-title`} className="surface scroll-mt-6 p-5 md:p-6">
      <h2 id={`${id}-title`} className="font-medium">{title}</h2>
      {description && <p className="mt-1 text-sm text-muted-foreground">{description}</p>}
      <div className="mt-5">{children}</div>
    </section>
  );
}

function ToggleRow({ title, hint, checked, onChange, disabled, large }: { title: string; hint?: string; checked: boolean; onChange: (v: boolean) => void; disabled?: boolean; large?: boolean }) {
  return (
    <label className={cn("flex cursor-pointer items-start justify-between gap-4", large && "rounded-sm border border-border bg-card p-4", disabled && "cursor-default opacity-50")}>
      <span>
        <span className={cn("block font-medium", large ? "text-base" : "text-sm")}>{title}</span>
        {hint && <span className="mt-1 block text-xs leading-relaxed text-muted-foreground">{hint}</span>}
      </span>
      <Switch checked={checked} disabled={disabled} onCheckedChange={onChange} aria-label={title} className="mt-0.5 shrink-0" />
    </label>
  );
}

function ActionRow({ icon, title, hint, action }: { icon: ReactNode; title: string; hint: string; action: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border py-4 first:border-t-0 first:pt-0 last:pb-0">
      <div className="flex min-w-0 items-start gap-3">
        <span className="mt-0.5 text-primary">{icon}</span>
        <div className="min-w-0">
          <p className="text-sm font-medium">{title}</p>
          <p className="text-xs text-muted-foreground">{hint}</p>
        </div>
      </div>
      {action}
    </div>
  );
}

export default function DailyRhythmPage() {
  const { companion, presence, setPresence, refreshPresence } = useCompanion();
  const name = companion?.name ?? "She";
  const [rhythm, setRhythm] = useState<DailyRhythm | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [previewOpen, setPreviewOpen] = useState(false);
  const [confirm, setConfirm] = useState<"reset" | "clear" | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [notifyOn, setNotifyOn] = useState(false);

  const load = useCallback(() => {
    setLoadError(null);
    api.rhythm.get().then(setRhythm).catch((e) => setLoadError(errorMessage(e)));
  }, []);
  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect
    load();
    setNotifyOn(notificationsEnabled());
  }, [load]);
  useLayoutEffect(() => () => { setPreviewOpen(false); setConfirm(null); }, []);

  /** Optimistic save: the UI updates at once and rolls back on error. */
  async function save(patch: RhythmPatch) {
    if (!rhythm) return;
    const before = rhythm;
    setRhythm({ ...rhythm, ...patch } as DailyRhythm);
    setErrors({});
    try {
      setRhythm(await api.rhythm.update(patch));
      void refreshPresence();
    } catch (e) {
      setRhythm(before);
      if (e instanceof ApiError && e.fields) setErrors(e.fields);
      toast.error(errorMessage(e));
    }
  }

  async function run(label: string, fn: () => Promise<void>, done: string) {
    setBusy(label);
    try {
      await fn();
      toast.success(done);
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setBusy(null);
      setConfirm(null);
    }
  }

  if (loadError) {
    return (
      <Page>
        <PageHeader title="Her Daily Rhythm" />
        <div className="surface mt-8 flex flex-wrap items-center justify-between gap-3 p-5 text-sm">
          <span>Couldn&apos;t load her rhythm: {loadError}</span>
          <Button size="sm" variant="outline" onClick={load}>Try again</Button>
        </div>
      </Page>
    );
  }
  if (!rhythm) {
    return (
      <Page>
        <Skeleton className="h-12 w-64" />
        <div className="mt-8 grid gap-4">{[1, 2, 3, 4].map((i) => <Skeleton key={i} className="h-44 rounded-2xl" />)}</div>
      </Page>
    );
  }

  const r = rhythm.routine;
  const p = rhythm.proactive;
  const q = rhythm.quiet_hours;
  const pausedUntil = presence?.paused_until ?? rhythm.paused_until;
  const learned = rhythm.learned.has_data && rhythm.learned.usual_hours?.length
    ? `${name} has noticed you usually chat around ${rhythm.learned.usual_hours.map(hourName).join(", ")}. She plans her breaks around that.`
    : `${name} is still learning when you like to chat.`;

  return (
    <Page>
      <PageHeader
        title="Her Daily Rhythm"
        description="Personalise how she spends her day and when she reaches out."
        actions={<Button variant="outline" onClick={() => setPreviewOpen(true)}><Eye /> Preview her routine</Button>}
      />

      <div className="mt-8 grid gap-5">
        <section id="adaptive" aria-label="Adaptive availability" className="surface p-1.5">
          <ToggleRow
            large
            title="Adaptive availability"
            hint="Let her follow a natural daily rhythm, take occasional breaks and wind down at night. When it's off, she stays around unless you change it."
            checked={rhythm.adaptive}
            onChange={(v) => void save({ adaptive: v })}
          />
          {pausedUntil && rhythm.adaptive && (
            <p className="px-4 pt-1 pb-3 text-xs text-amber-700 dark:text-amber-200/90">Paused until {timeOf(pausedUntil)}. She stays around until then.</p>
          )}
        </section>

        <Section id="routine" title="Daily routine" description={rhythm.adaptive ? undefined : "Used when adaptive availability is on. Her waking hours also shape when she may message you first."}>
          <div className="grid gap-5">
            <div className="grid gap-4 sm:grid-cols-2">
              <Field id="wake" label="Wakes up around">
                <TimeSelect id="wake" value={r.wake_time} onChange={(v) => void save({ routine: { ...r, wake_time: v } })} />
              </Field>
              <Field id="sleep" label="Goes to sleep around" error={errors["routine.sleep_time"]}>
                <TimeSelect id="sleep" value={r.sleep_time} onChange={(v) => void save({ routine: { ...r, sleep_time: v } })} />
              </Field>
            </div>
            <ToggleRow
              title="Night routine"
              hint={`She winds down about 30 minutes before ${clockLabel(r.sleep_time)} and rests until ${clockLabel(r.wake_time)}. If you're chatting, she stays up for you.`}
              checked={r.night_routine}
              onChange={(v) => void save({ routine: { ...r, night_routine: v } })}
            />
            <ToggleRow
              title="Short breaks"
              hint="A few minutes away now and then, never in the middle of a conversation. She comes back on her own."
              checked={r.breaks}
              onChange={(v) => void save({ routine: { ...r, breaks: v } })}
            />
            <div className="grid gap-2">
              <span className="text-[13px] font-medium text-foreground/90">How often she takes a break</span>
              <Segmented
                label="Break frequency"
                value={r.break_frequency}
                disabled={!r.breaks}
                onChange={(v) => void save({ routine: { ...r, break_frequency: v } })}
                options={[{ value: "less", label: "Less often" }, { value: "balanced", label: "Balanced" }, { value: "more", label: "More often" }]}
              />
            </div>
            <p className="flex items-start gap-2 text-xs text-muted-foreground"><Brain className="mt-0.5 size-3.5 shrink-0" />{learned}</p>
          </div>
        </Section>

        <Section id="proactive" title="Messages from her">
          <div className="grid gap-5">
            <ToggleRow
              large
              title="Let her message you first"
              hint="She can occasionally start a conversation when there's something worth sharing. Never during quiet hours, and she won't double-text if you don't reply."
              checked={p.enabled}
              onChange={(v) => void save({ proactive: { ...p, enabled: v } })}
            />
            <div className={cn("grid gap-5 transition-opacity", !p.enabled && "pointer-events-none opacity-50")} aria-disabled={!p.enabled}>
              <div className="grid gap-4">
                {KINDS.map((k) => (
                  <ToggleRow
                    key={k.key}
                    title={k.label}
                    hint={k.hint}
                    checked={p.kinds[k.key]}
                    disabled={!p.enabled}
                    onChange={(v) => void save({ proactive: { ...p, kinds: { ...p.kinds, [k.key]: v } } })}
                  />
                ))}
              </div>
              <div className="grid gap-2">
                <span className="text-[13px] font-medium text-foreground/90">How often</span>
                <Segmented
                  label="Proactive frequency"
                  value={p.frequency}
                  disabled={!p.enabled}
                  onChange={(v) => void save({ proactive: { ...p, frequency: v } })}
                  options={[{ value: "minimal", label: "Minimal" }, { value: "balanced", label: "Balanced" }, { value: "frequent", label: "Frequent" }]}
                />
                <p className="text-xs text-muted-foreground">
                  At most <span className="text-foreground">{p.daily_max} message{p.daily_max > 1 ? "s" : ""} a day</span>, a few hours apart.
                </p>
              </div>
              {notificationsSupported() && (
                <ToggleRow
                  title="Browser notifications"
                  hint="Show a notification when she messages you while this app is open in another tab. Saved in this browser."
                  checked={notifyOn}
                  disabled={!p.enabled}
                  onChange={(v) => void setNotifications(v).then((on) => {
                    setNotifyOn(on);
                    if (v && !on) toast.error("Notifications are blocked in your browser settings.");
                  })}
                />
              )}
            </div>
          </div>
        </Section>

        <Section id="quiet" title="Quiet hours" description="She never starts a conversation in these hours, whatever else is on.">
          <div className="grid gap-5">
            <div className="grid gap-4 sm:grid-cols-3">
              <Field id="quiet-start" label="From">
                <HourSelect id="quiet-start" value={q.start_hour} onChange={(h) => void save({ quiet_hours: { ...q, start_hour: h } })} />
              </Field>
              <Field id="quiet-end" label="Until">
                <HourSelect id="quiet-end" value={q.end_hour} onChange={(h) => void save({ quiet_hours: { ...q, end_hour: h } })} />
              </Field>
              <Field id="quiet-tz" label="Time zone" error={errors["quiet_hours.timezone"]}>
                <select id="quiet-tz" className={selectClass} value={q.timezone} onChange={(e) => void save({ quiet_hours: { ...q, timezone: e.target.value } })}>
                  {timezones().map((z) => <option key={z} value={z}>{z.replaceAll("_", " ")}</option>)}
                </select>
              </Field>
            </div>
            <ToggleRow
              title="Silence notifications"
              hint="No notifications in quiet hours. If you're chatting late, she may still say goodnight in the conversation."
              checked={q.suppress_notifications}
              onChange={(v) => void save({ quiet_hours: { ...q, suppress_notifications: v } })}
            />
          </div>
        </Section>

        <Section id="control" title="Personalisation & control" description="Everything she learns about your routine stays yours to pause, reset or delete.">
          <div>
            <ActionRow
              icon={pausedUntil ? <Play className="size-4" /> : <Pause className="size-4" />}
              title={pausedUntil ? "Adaptive behaviour is paused" : "Pause adaptive behaviour"}
              hint={pausedUntil ? `She stays around until ${timeOf(pausedUntil)}.` : "She stays around until tomorrow morning, then her rhythm resumes."}
              action={
                <Button
                  size="sm"
                  variant="outline"
                  disabled={busy === "pause" || !rhythm.adaptive}
                  onClick={() => void run("pause", async () => {
                    const a = await api.availability.update({ paused: !pausedUntil });
                    setPresence(a);
                    setRhythm((cur) => cur && { ...cur, paused_until: a.paused_until });
                  }, pausedUntil ? "Her rhythm is back on" : "Paused until tomorrow morning")}
                >
                  {busy === "pause" && <Spinner />} {pausedUntil ? "Resume" : "Pause"}
                </Button>
              }
            />
            <ActionRow
              icon={<MessageCircleOff className="size-4" />}
              title="Turn off messages from her"
              hint="She'll only reply when you write. Anything already planned is cancelled."
              action={<Button size="sm" variant="outline" disabled={!p.enabled} onClick={() => void save({ proactive: { ...p, enabled: false } })}>Turn off</Button>}
            />
            <ActionRow
              icon={<Eye className="size-4" />}
              title="Preview her behaviour"
              hint="See how a day with these settings might look and sound."
              action={<Button size="sm" variant="outline" onClick={() => setPreviewOpen(true)}>Preview</Button>}
            />
            <ActionRow
              icon={<RotateCcw className="size-4" />}
              title="Reset learned routine"
              hint="Forget the hours you usually chat. She'll start learning again."
              action={<Button size="sm" variant="outline" onClick={() => setConfirm("reset")}>Reset</Button>}
            />
            <ActionRow
              icon={<Trash2 className="size-4" />}
              title="Clear behavioural activity data"
              hint="Delete the learned routine, the history of her status changes and when you were last active."
              action={<Button size="sm" variant="destructive" onClick={() => setConfirm("clear")}>Clear</Button>}
            />
          </div>
        </Section>

        <p className="flex items-start gap-2 px-1 text-xs leading-relaxed text-muted-foreground">
          <Bell className="mt-0.5 size-3.5 shrink-0" />
          {name}&apos;s breaks, rest and sleep are simulated to make her feel more natural. She&apos;s an AI: she doesn&apos;t really go
          anywhere, and you can always message her.
        </p>
      </div>

      <RoutinePreview open={previewOpen} onOpenChange={setPreviewOpen} />

      <AlertDialog open={confirm !== null} onOpenChange={(o) => !o && setConfirm(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{confirm === "reset" ? "Reset her learned routine?" : "Clear behavioural activity data?"}</AlertDialogTitle>
            <AlertDialogDescription>
              {confirm === "reset"
                ? `${name} will forget which hours you usually chat. Your messages and memories stay.`
                : "This deletes the learned routine, the history of her status changes and your last-active time. Your messages and memories stay. This can't be undone."}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={busy !== null}
              onClick={() =>
                confirm === "reset"
                  ? void run("reset", async () => setRhythm(await api.rhythm.resetLearning()), "Learned routine reset")
                  : void run("clear", async () => setRhythm(await api.rhythm.clearActivity()), "Activity data cleared")
              }
            >
              {busy && <Spinner />} {confirm === "reset" ? "Reset" : "Clear"}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Page>
  );
}
