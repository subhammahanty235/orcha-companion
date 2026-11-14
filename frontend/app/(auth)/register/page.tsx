"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Field, Spinner } from "@/components/ui-ext/field";
import { useGuard } from "@/hooks/use-session";
import { api, ApiError, errorMessage } from "@/lib/api";
import { toast } from "sonner";

const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];

function ageOn(y: number, m: number, d: number, now = new Date()) {
  let age = now.getFullYear() - y;
  if (now.getMonth() + 1 < m || (now.getMonth() + 1 === m && now.getDate() < d)) age--;
  return age;
}

const selectClass =
  "h-12 w-full rounded-sm border border-input bg-card px-4 text-base outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/20 aria-invalid:border-destructive";

export default function RegisterPage() {
  const { setSession } = useGuard("guest");
  const router = useRouter();
  const [form, setForm] = useState({ email: "", password: "", display_name: "", day: "", month: "", year: "", signup_code: "" });
  const [adult, setAdult] = useState(false);
  const [terms, setTerms] = useState(false);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const thisYear = new Date().getFullYear();

  const set = (k: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) =>
    setForm((f) => ({ ...f, [k]: e.target.value }));

  function validate() {
    const e: Record<string, string> = {};
    if (!/^\S+@\S+\.\S+$/.test(form.email)) e.email = "Enter a valid email address.";
    if (form.password.length < 10) e.password = "Use at least 10 characters.";
    const y = +form.year, m = +form.month, d = +form.day;
    if (!y || !m || !d) e.date_of_birth = "Enter your date of birth.";
    else if (ageOn(y, m, d) < 18) e.date_of_birth = "You must be 18 or older to use this app.";
    if (!adult) e.confirm_adult = "Please confirm you are 18 or older.";
    if (!terms) e.accept_terms = "Please accept the terms to continue.";
    return e;
  }

  async function submit(ev: React.FormEvent) {
    ev.preventDefault();
    const e = validate();
    setErrors(e);
    if (Object.keys(e).length) return;
    setBusy(true);
    try {
      const pad = (n: string) => n.padStart(2, "0");
      const s = await api.auth.register({
        email: form.email,
        password: form.password,
        display_name: form.display_name,
        date_of_birth: `${form.year}-${pad(form.month)}-${pad(form.day)}`,
        confirm_adult: adult,
        accept_terms: terms,
        timezone: Intl.DateTimeFormat().resolvedOptions().timeZone,
        signup_code: form.signup_code.trim(),
      });
      setSession(s.user, s.has_companion);
      router.replace("/onboarding");
    } catch (err) {
      if (err instanceof ApiError && err.fields) setErrors(err.fields);
      else if (err instanceof ApiError && err.code === "email_taken") setErrors({ email: err.message });
      else toast.error(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div>
      <h1 className="font-display text-4xl">Create your account</h1>
      <p className="mt-2 text-sm text-muted-foreground">Then you&apos;ll design your companion. Takes about three minutes.</p>
      <form onSubmit={submit} noValidate className="mt-8 grid gap-4">
        <Field id="signup_code" label="Invite code" hint="Orcha is invite-only for now." error={errors.signup_code}>
          <Input id="signup_code" autoComplete="off" maxLength={64} value={form.signup_code} onChange={set("signup_code")} aria-invalid={!!errors.signup_code} />
        </Field>
        <Field id="email" label="Email" error={errors.email}>
          <Input id="email" type="email" autoComplete="email" value={form.email} onChange={set("email")} aria-invalid={!!errors.email} />
        </Field>
        <Field id="password" label="Password" hint="At least 10 characters." error={errors.password}>
          <Input id="password" type="password" autoComplete="new-password" value={form.password} onChange={set("password")} aria-invalid={!!errors.password} />
        </Field>
        <Field id="display_name" label="What should she call you?" hint="Optional. You can change it later." error={errors.display_name}>
          <Input id="display_name" autoComplete="given-name" maxLength={40} value={form.display_name} onChange={set("display_name")} />
        </Field>
        <fieldset className="grid gap-1.5">
          <legend className="mb-1.5 text-[13px] font-medium">Date of birth</legend>
          <div className="grid grid-cols-[1fr_1.6fr_1.2fr] gap-2">
            <select aria-label="Day" className={selectClass} value={form.day} onChange={set("day")} aria-invalid={!!errors.date_of_birth}>
              <option value="">Day</option>
              {Array.from({ length: 31 }, (_, i) => <option key={i + 1} value={i + 1}>{i + 1}</option>)}
            </select>
            <select aria-label="Month" className={selectClass} value={form.month} onChange={set("month")} aria-invalid={!!errors.date_of_birth}>
              <option value="">Month</option>
              {MONTHS.map((m, i) => <option key={m} value={i + 1}>{m}</option>)}
            </select>
            <select aria-label="Year" className={selectClass} value={form.year} onChange={set("year")} aria-invalid={!!errors.date_of_birth}>
              <option value="">Year</option>
              {Array.from({ length: 100 }, (_, i) => thisYear - i).map((y) => <option key={y} value={y}>{y}</option>)}
            </select>
          </div>
          {errors.date_of_birth && <p className="text-xs text-destructive" role="alert">{errors.date_of_birth}</p>}
        </fieldset>
        <div className="grid gap-3 rounded-sm border border-border bg-card p-3.5">
          <label className="flex items-start gap-2.5 text-sm">
            <Checkbox checked={adult} onCheckedChange={(v) => setAdult(!!v)} aria-invalid={!!errors.confirm_adult} className="mt-0.5" />
            <span>I confirm I am 18 or older. This app contains mature, romantic themes.</span>
          </label>
          {errors.confirm_adult && <p className="text-xs text-destructive" role="alert">{errors.confirm_adult}</p>}
          <label className="flex items-start gap-2.5 text-sm">
            <Checkbox checked={terms} onCheckedChange={(v) => setTerms(!!v)} aria-invalid={!!errors.accept_terms} className="mt-0.5" />
            <span>I understand my companion is an AI, not a real person, and I agree to the terms and privacy policy.</span>
          </label>
          {errors.accept_terms && <p className="text-xs text-destructive" role="alert">{errors.accept_terms}</p>}
        </div>
        <Button type="submit" size="lg" className="mt-2 h-10" disabled={busy}>
          {busy && <Spinner />} Create account
        </Button>
      </form>
      <p className="mt-6 text-center text-sm text-muted-foreground">
        Already have an account?{" "}
        <Link href="/login" className="text-foreground underline-offset-4 hover:underline">Sign in</Link>
      </p>
    </div>
  );
}
