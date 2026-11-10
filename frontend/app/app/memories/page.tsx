"use client";

import { Brain, CalendarDays, Pencil, Plus, Repeat, Search, Trash2 } from "lucide-react";
import { useEffect, useLayoutEffect, useMemo, useState } from "react";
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
import { Slider } from "@/components/ui/slider";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { Chip, Field, Spinner } from "@/components/ui-ext/field";
import { Page, PageHeader } from "@/components/ui-ext/page";
import { useCompanion } from "@/hooks/use-companion";
import { api, ApiError, errorMessage } from "@/lib/api";
import { formatEventDate } from "@/lib/dates";
import { MEMORY_TYPES } from "@/lib/options";
import type { Memory, MemoryType } from "@/types";

type Draft = {
  id?: string;
  memory_type: MemoryType;
  content: string;
  importance: number;
  event_date: string;
  yearly: boolean;
};

const emptyDraft: Draft = { memory_type: "profile", content: "", importance: 0.7, event_date: "", yearly: false };

function toDraft(m: Memory): Draft {
  return { id: m.id, memory_type: m.memory_type, content: m.content, importance: m.importance, event_date: m.event_date ?? "", yearly: m.recurrence === "yearly" };
}

function MemoryDialog({ draft, onClose, onSaved }: { draft: Draft | null; onClose: () => void; onSaved: (m: Memory) => void }) {
  const [value, setValue] = useState<Draft | null>(draft);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  // eslint-disable-next-line react-hooks/set-state-in-effect
  useEffect(() => { setValue(draft); setError(""); }, [draft]);
  if (!value) return null;

  async function save() {
    if (!value) return;
    if (value.content.trim().length < 2) return setError("Write at least a couple of words.");
    setBusy(true);
    try {
      const body = {
        memory_type: value.memory_type,
        content: value.content,
        importance: value.importance,
        event_date: value.event_date || null,
        recurrence: value.event_date && value.yearly ? ("yearly" as const) : ("none" as const),
      };
      const m = value.id ? await api.memories.update(value.id, body) : await api.memories.create(body);
      onSaved(m);
      toast.success(value.id ? "Memory updated" : "Memory added");
    } catch (e) {
      setError(e instanceof ApiError && e.fields ? Object.values(e.fields)[0] : errorMessage(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog open={!!draft} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{value.id ? "Edit memory" : "Add a memory"}</DialogTitle>
          <DialogDescription>Write it the way you&apos;d want her to remember it.</DialogDescription>
        </DialogHeader>
        <div className="grid gap-4">
          <div className="flex flex-wrap gap-1.5">
            {MEMORY_TYPES.filter((t) => t.value !== "summary").map((t) => (
              <Chip key={t.value} selected={value.memory_type === t.value} onClick={() => setValue({ ...value, memory_type: t.value })}>{t.label}</Chip>
            ))}
          </div>
          <Field id="mem-content" label="Memory" error={error}>
            <Textarea id="mem-content" rows={3} maxLength={500} value={value.content} onChange={(e) => setValue({ ...value, content: e.target.value })} placeholder="My sister Priya is starting medical school in August." />
          </Field>
          <div className="grid gap-3 sm:grid-cols-[1fr_auto] sm:items-end">
            <Field id="mem-date" label="Date (optional)" hint="She'll bring it up around this day.">
              <Input id="mem-date" type="date" value={value.event_date} onChange={(e) => setValue({ ...value, event_date: e.target.value })} />
            </Field>
            <label className="flex h-9 items-center gap-2 text-sm text-muted-foreground sm:mb-6">
              <Switch checked={value.yearly} disabled={!value.event_date} onCheckedChange={(v) => setValue({ ...value, yearly: v })} />
              Every year
            </label>
          </div>
          <div className="grid gap-2">
            <div className="flex justify-between text-xs text-muted-foreground"><span>Minor detail</span><span>Very important</span></div>
            <Slider aria-label="Importance" min={0} max={100} value={[Math.round(value.importance * 100)]} onValueChange={(v) => setValue({ ...value, importance: (Array.isArray(v) ? v[0] : v) / 100 })} />
          </div>
        </div>
        <DialogFooter>
          <Button variant="ghost" onClick={onClose}>Cancel</Button>
          <Button onClick={() => void save()} disabled={busy}>{busy && <Spinner />} Save</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export default function MemoriesPage() {
  const { companion } = useCompanion();
  const name = companion?.name ?? "She";
  const [memories, setMemories] = useState<Memory[] | null>(null);
  const [semantic, setSemantic] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [filter, setFilter] = useState<MemoryType | "all">("all");
  const [query, setQuery] = useState("");
  const [editing, setEditing] = useState<Draft | null>(null);
  const [deleting, setDeleting] = useState<Memory | null>(null);
  const [clearing, setClearing] = useState(false);
  const [busy, setBusy] = useState(false);

  const load = () =>
    api.memories.list().then((r) => { setMemories(r.memories); setSemantic(r.semantic_search); setError(null); }).catch((e) => setError(errorMessage(e)));
  useEffect(() => { void load(); }, []);
  // Close dialogs if this route is hidden by a navigation.
  useLayoutEffect(() => () => { setEditing(null); setDeleting(null); setClearing(false); }, []);

  const shown = useMemo(() => {
    const q = query.trim().toLowerCase();
    return (memories ?? []).filter((m) => (filter === "all" || m.memory_type === filter) && (!q || m.content.toLowerCase().includes(q)));
  }, [memories, filter, query]);

  async function remove(m: Memory) {
    setBusy(true);
    try {
      await api.memories.remove(m.id);
      setMemories((cur) => cur?.filter((x) => x.id !== m.id) ?? null);
      toast.success("Memory deleted");
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setBusy(false);
      setDeleting(null);
    }
  }

  async function clearAll() {
    setBusy(true);
    try {
      const r = await api.memories.clear();
      setMemories([]);
      toast.success(`Deleted ${r.deleted} memor${r.deleted === 1 ? "y" : "ies"}`);
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setBusy(false);
      setClearing(false);
    }
  }

  return (
    <Page>
      <PageHeader
        title="Memories"
        description={`What ${name} remembers about you. She only remembers things you've said. Edit or delete anything, any time.`}
        actions={
          <>
            <Button variant="outline" onClick={() => setEditing(emptyDraft)}><Plus /> Add</Button>
            <Button variant="destructive" onClick={() => setClearing(true)} disabled={!memories?.length}><Trash2 /> Clear all</Button>
          </>
        }
      />

      <div className="mt-8 grid gap-3">
        <div className="relative max-w-md">
          <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input aria-label="Search memories" placeholder="Search memories" className="pl-9" value={query} onChange={(e) => setQuery(e.target.value)} />
        </div>
        <div className="flex flex-wrap gap-1.5">
          <Chip selected={filter === "all"} onClick={() => setFilter("all")}>All</Chip>
          {MEMORY_TYPES.map((t) => <Chip key={t.value} selected={filter === t.value} onClick={() => setFilter(t.value)}>{t.label}</Chip>)}
        </div>
      </div>

      <div className="mt-6 grid gap-3">
        {error ? (
          <div className="surface flex items-center justify-between p-5 text-sm">
            <span>Couldn&apos;t load memories: {error}</span>
            <Button size="sm" variant="outline" onClick={() => void load()}>Try again</Button>
          </div>
        ) : memories === null ? (
          Array.from({ length: 4 }, (_, i) => <Skeleton key={i} className="h-20 rounded-2xl" />)
        ) : shown.length === 0 ? (
          <div className="surface flex flex-col items-center px-6 py-14 text-center">
            <Brain className="size-8 text-primary" />
            <p className="mt-4 font-medium">{memories.length === 0 ? "No memories yet" : "Nothing matches"}</p>
            <p className="mt-1 max-w-sm text-sm text-muted-foreground">
              {memories.length === 0
                ? `As you talk, ${name} picks up the things that matter (people, plans, what you like) and they appear here a little after the conversation.`
                : "Try a different search or filter."}
            </p>
          </div>
        ) : (
          shown.map((m) => (
            <article key={m.id} className="surface group flex items-start gap-4 p-4">
              <div className="min-w-0 flex-1">
                <p className="flex flex-wrap items-center gap-2 text-[11px] tracking-wide text-muted-foreground uppercase">
                  {MEMORY_TYPES.find((t) => t.value === m.memory_type)?.label}
                  <span className="normal-case">· {m.source === "user" ? "added by you" : "from your chats"}</span>
                  {m.importance >= 0.75 && <span className="rounded-full bg-primary/15 px-1.5 py-0.5 text-[10px] text-primary normal-case">important</span>}
                </p>
                <p className="mt-1.5 leading-relaxed">{m.content}</p>
                {m.event_date && (
                  <p className="mt-2 inline-flex items-center gap-1.5 rounded-full bg-primary/10 px-2.5 py-1 text-xs text-primary">
                    {m.recurrence === "yearly" ? <Repeat className="size-3.5" /> : <CalendarDays className="size-3.5" />}
                    {formatEventDate(m.event_date, m.recurrence === "yearly")}
                  </p>
                )}
                <p className="mt-1.5 text-xs text-muted-foreground">
                  Saved {new Date(m.created_at).toLocaleDateString()}
                  {m.last_accessed_at && ` · last used ${new Date(m.last_accessed_at).toLocaleDateString()}`}
                </p>
              </div>
              <div className="flex gap-1">
                <Button variant="ghost" size="icon-sm" aria-label="Edit memory" onClick={() => setEditing(toDraft(m))}><Pencil /></Button>
                <Button variant="ghost" size="icon-sm" aria-label="Delete memory" onClick={() => setDeleting(m)}><Trash2 /></Button>
              </div>
            </article>
          ))
        )}
      </div>
      {memories && memories.length > 0 && (
        <p className="mt-6 text-xs text-muted-foreground">
          {semantic ? "Memories are matched by meaning (semantic search)." : "Memories are matched by keywords. Configure an embedding model for semantic matching."}
        </p>
      )}

      <MemoryDialog
        draft={editing}
        onClose={() => setEditing(null)}
        onSaved={(m) => {
          setMemories((cur) => {
            const list = cur ?? [];
            return list.some((x) => x.id === m.id) ? list.map((x) => (x.id === m.id ? m : x)) : [m, ...list];
          });
          setEditing(null);
        }}
      />

      <AlertDialog open={!!deleting} onOpenChange={(o) => !o && setDeleting(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete this memory?</AlertDialogTitle>
            <AlertDialogDescription>{name} will no longer remember: &ldquo;{deleting?.content}&rdquo;</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction variant="destructive" disabled={busy} onClick={() => deleting && void remove(deleting)}>Delete</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={clearing} onOpenChange={setClearing}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Clear all memories?</AlertDialogTitle>
            <AlertDialogDescription>
              {name} will forget everything she has learned about you, including the summary of earlier conversations. Your
              messages stay. This can&apos;t be undone.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction variant="destructive" disabled={busy} onClick={() => void clearAll()}>Clear all</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Page>
  );
}
