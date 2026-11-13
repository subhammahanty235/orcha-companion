import Link from "next/link";
import { cn } from "@/lib/utils";

export const PRODUCT_NAME = "Orcha";

export function Logo({ className, href = "/" }: { className?: string; href?: string }) {
  return (
    <Link href={href} className={cn("inline-flex items-center gap-2 rounded-md outline-none focus-visible:ring-2 focus-visible:ring-ring", className)}>
      <span aria-hidden className="relative grid size-7 place-items-center rounded-full bg-primary">
        <span className="size-2.5 rounded-full bg-background/90" />
      </span>
      <span className="font-display text-xl">{PRODUCT_NAME}</span>
    </Link>
  );
}
