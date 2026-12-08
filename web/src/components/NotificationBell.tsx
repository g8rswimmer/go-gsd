import { useEffect, useState } from "react";
import { Link, useLocation } from "react-router-dom";
import { api } from "../api";

/** Tell the bell something about notifications changed, so it counts again at once. */
export const NOTIFICATIONS_CHANGED = "gsd:notifications";

const POLL_MS = 30_000;

/** The top bar's link to notifications, with the unread count. */
export function NotificationBell() {
  const [unread, setUnread] = useState(0);
  const { pathname } = useLocation();

  useEffect(() => {
    let alive = true;
    const load = () => {
      api.notifications("?limit=1").then(
        (r) => alive && setUnread(r.unread),
        () => undefined, // a missed poll is not worth interrupting anyone for
      );
    };
    load();
    const timer = window.setInterval(load, POLL_MS);
    window.addEventListener("focus", load);
    window.addEventListener(NOTIFICATIONS_CHANGED, load);
    return () => {
      alive = false;
      window.clearInterval(timer);
      window.removeEventListener("focus", load);
      window.removeEventListener(NOTIFICATIONS_CHANGED, load);
    };
  }, [pathname]);

  return (
    <Link to="/notifications" className="bell" aria-label={unread > 0 ? `Notifications, ${unread} unread` : "Notifications"}>
      Notifications
      {unread > 0 && <span className="badge" aria-hidden="true">{unread > 99 ? "99+" : unread}</span>}
    </Link>
  );
}
