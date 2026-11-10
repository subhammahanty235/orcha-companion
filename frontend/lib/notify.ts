/**
 * Optional browser notifications for messages she sends unprompted. They
 * only work while the app is open in a tab (there is no push service yet),
 * and the choice is stored in this browser only.
 */
const KEY = "orcha.notify";

export function notificationsSupported() {
  return typeof window !== "undefined" && "Notification" in window;
}

export function notificationsEnabled() {
  if (!notificationsSupported() || Notification.permission !== "granted") return false;
  try {
    return localStorage.getItem(KEY) === "1";
  } catch {
    return false;
  }
}

/** Turns notifications on (asking the browser for permission) or off. Returns the new state. */
export async function setNotifications(on: boolean): Promise<boolean> {
  if (!notificationsSupported()) return false;
  if (on && Notification.permission !== "granted") {
    if ((await Notification.requestPermission()) !== "granted") return false;
  }
  try {
    localStorage.setItem(KEY, on ? "1" : "0");
  } catch {}
  return on;
}

export function notify(title: string, body: string) {
  if (!notificationsEnabled()) return;
  try {
    const n = new Notification(title, { body: body.length > 140 ? `${body.slice(0, 139)}…` : body, tag: "orcha-message" });
    n.onclick = () => {
      window.focus();
      n.close();
    };
  } catch {}
}
