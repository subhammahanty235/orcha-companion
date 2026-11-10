"use client";

import { ArrowUp } from "lucide-react";
import { forwardRef, useImperativeHandle, useLayoutEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

const MAX = 4000;

export type ComposerHandle = { setText: (t: string) => void; focus: () => void };

type Props = {
  disabled?: boolean;
  busy?: boolean;
  placeholder: string;
  onSend: (text: string) => Promise<boolean>;
};

/** Enter sends, Shift+Enter adds a new line. Grows up to six lines. */
export const Composer = forwardRef<ComposerHandle, Props>(function Composer({ disabled, busy, placeholder, onSend }, ref) {
  const [text, setText] = useState("");
  const area = useRef<HTMLTextAreaElement>(null);

  useImperativeHandle(ref, () => ({
    setText: (t) => {
      setText(t);
      requestAnimationFrame(() => area.current?.focus());
    },
    focus: () => area.current?.focus(),
  }));

  useLayoutEffect(() => {
    const el = area.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight, 160)}px`;
  }, [text]);

  const canSend = !disabled && !busy && text.trim().length > 0 && text.length <= MAX;

  async function submit() {
    if (!canSend) return;
    const value = text;
    setText("");
    const ok = await onSend(value);
    if (!ok) setText(value); // keep what they wrote if it wasn't accepted
    area.current?.focus();
  }

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
      className={cn(
        "relative flex items-end gap-2 rounded-2xl border border-border bg-card/80 p-2 shadow-lg shadow-black/20 transition-colors focus-within:border-white/20",
        disabled && "opacity-60",
      )}
    >
      <label htmlFor="composer" className="sr-only">Message</label>
      <textarea
        id="composer"
        ref={area}
        rows={1}
        value={text}
        disabled={disabled}
        placeholder={placeholder}
        maxLength={MAX + 200}
        onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
            e.preventDefault();
            void submit();
          }
        }}
        className="max-h-40 min-h-9 flex-1 resize-none bg-transparent px-2 py-1.5 text-[15px] leading-relaxed outline-none placeholder:text-muted-foreground disabled:cursor-not-allowed"
      />
      {text.length > MAX - 300 && (
        <span className={cn("absolute -top-6 right-2 text-xs", text.length > MAX ? "text-destructive" : "text-muted-foreground")}>
          {text.length}/{MAX}
        </span>
      )}
      <Button type="submit" size="icon" className="size-9 shrink-0 rounded-xl" disabled={!canSend} aria-label="Send message">
        <ArrowUp className="size-4" />
      </Button>
    </form>
  );
});
