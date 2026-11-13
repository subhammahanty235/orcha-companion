"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Field, Spinner } from "@/components/ui-ext/field";
import { useGuard } from "@/hooks/use-session";
import { api, ApiError, errorMessage } from "@/lib/api";

export default function LoginPage() {
  const { setSession, status, error: sessionError } = useGuard("guest");
  const router = useRouter();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    if (!email || !password) {
      setError("Enter your email and password.");
      return;
    }
    setBusy(true);
    try {
      const s = await api.auth.login(email, password);
      setSession(s.user, s.has_companion);
      router.replace(s.has_companion ? "/app/chat" : "/onboarding");
    } catch (err) {
      if (err instanceof ApiError && (err.status === 401 || err.status === 429)) setError(err.message);
      else toast.error(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div>
      <h1 className="font-display text-4xl">Welcome back</h1>
      <p className="mt-2 text-sm text-muted-foreground">She&apos;s been waiting to hear from you.</p>
      {status === "error" && (
        <p className="mt-6 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-sm text-amber-800 dark:text-amber-200" role="alert">
          {sessionError} The backend may not be running.
        </p>
      )}
      <form onSubmit={submit} noValidate className="mt-8 grid gap-4">
        <Field id="email" label="Email">
          <Input id="email" type="email" autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} />
        </Field>
        <Field
          id="password"
          label={
            <span className="flex w-full items-center justify-between">
              Password
              <Link href="/forgot-password" className="text-xs font-normal text-muted-foreground hover:text-foreground">
                Forgot password?
              </Link>
            </span>
          }
        >
          <Input id="password" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
        </Field>
        {error && <p className="text-sm text-destructive" role="alert">{error}</p>}
        <Button type="submit" size="lg" className="mt-2 h-10" disabled={busy}>
          {busy && <Spinner />} Sign in
        </Button>
      </form>
      <p className="mt-6 text-center text-sm text-muted-foreground">
        New here?{" "}
        <Link href="/register" className="text-foreground underline-offset-4 hover:underline">Create an account</Link>
      </p>
    </div>
  );
}
