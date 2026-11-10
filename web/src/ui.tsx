import { useCallback, useState, type ReactNode } from "react";
import { ApiError, type Role, type User } from "./api";

export const roleLabels: Record<Role, string> = {
  admin: "管理員",
  fta: "FTA",
  scorekeeper: "場控",
  head_ref: "主裁判",
  scorer: "人工記分員",
  referee: "裁判",
};

/** Admins can do everything; anyone else needs one of the named roles. */
export function can(user: User | null, ...roles: Role[]): boolean {
  return user !== null && (user.role === "admin" || roles.includes(user.role));
}

/** Runs a request and keeps any failure on screen where the user acted. */
export function useAction() {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const run = useCallback(async (action: () => Promise<unknown>) => {
    setBusy(true);
    setError("");
    try {
      await action();
    } catch (failure) {
      setError(failure instanceof ApiError ? failure.message : "無法連線到伺服器");
    } finally {
      setBusy(false);
    }
  }, []);
  return { error, busy, run };
}

export function ErrorText({ children }: { children: ReactNode }) {
  return children ? (
    <p role="alert" className="error">
      {children}
    </p>
  ) : null;
}

export function Card({ title, children }: { title?: ReactNode; children: ReactNode }) {
  return (
    <section className="card">
      {title && <h2>{title}</h2>}
      {children}
    </section>
  );
}

export const stationNames = ["R1", "R2", "R3", "B1", "B2", "B3"];

/** The earliest year a real timestamp can have; Go's zero time is year 1. */
const earliestRealYear = 2000;

/**
 * Formats a server timestamp as a local date and time, or returns the fallback
 * when the server sent Go's zero time or nothing at all.
 */
export function formatTimestamp(value: string | undefined, fallback = "—"): string {
  if (!value) return fallback;
  const time = new Date(value);
  if (Number.isNaN(time.getTime()) || time.getFullYear() < earliestRealYear) return fallback;
  return time.toLocaleString("zh-TW", { hour12: false });
}
