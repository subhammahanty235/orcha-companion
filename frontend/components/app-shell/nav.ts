import { Brain, CreditCard, Home, MessageCircleHeart, MoonStar, Palette, Settings, UserRound } from "lucide-react";

// No "new chat": there is one permanent conversation.
export const NAV = [
  { href: "/app", label: "Home", icon: Home },
  { href: "/app/chat", label: "Conversation", icon: MessageCircleHeart },
  { href: "/app/memories", label: "Memories", icon: Brain },
  { href: "/app/profile", label: "Companion profile", icon: UserRound },
  { href: "/app/personalise", label: "Personalisation", icon: Palette },
  { href: "/app/rhythm", label: "Her Daily Rhythm", icon: MoonStar },
  { href: "/app/settings", label: "Settings", icon: Settings },
  { href: "/app/billing", label: "Subscription", icon: CreditCard },
] as const;

export function isActive(pathname: string, href: string) {
  return href === "/app" ? pathname === "/app" : pathname.startsWith(href);
}
