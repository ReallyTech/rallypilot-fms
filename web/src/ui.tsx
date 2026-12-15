import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { rawErrorDetail } from "./messages";
import { ApiError, type Role, type User } from "./api";

export const roleLabels: Record<Role, string> = {
  admin: "管理員",
  fta: "FTA",
  scorekeeper: "場控",
  head_ref: "主裁判",
  scorer: "人工記分員",
  referee: "裁判",
};

interface ConfirmRequest {
  message: string;
  confirmLabel: string;
  resolve: (confirmed: boolean) => void;
}

/** Opens the page's confirm dialog; set while a ConfirmHost is mounted. */
let openConfirm: ((request: ConfirmRequest) => void) | null = null;

/**
 * Asks the person at the screen to confirm an action that cannot be undone, in a
 * dialog on the page rather than the browser's own box. Resolves to their answer.
 */
export function askConfirm(message: string, confirmLabel = "確定"): Promise<boolean> {
  return new Promise((resolve) => {
    if (openConfirm) openConfirm({ message, confirmLabel, resolve });
    else resolve(window.confirm(message));
  });
}

/** The dialog askConfirm opens; mount it once. Focus starts on 取消, so Enter alone never confirms; Escape answers no too. */
export function ConfirmHost() {
  const [request, setRequest] = useState<ConfirmRequest | null>(null);
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    openConfirm = (next) =>
      setRequest((current) => {
        // A second question replaces the first, which counts as cancelled.
        if (current && current !== next) current.resolve(false);
        return next;
      });
    return () => {
      openConfirm = null;
    };
  }, []);
  useEffect(() => {
    if (request && dialog.current && !dialog.current.open) dialog.current.showModal?.();
  }, [request]);
  function answer(confirmed: boolean) {
    request?.resolve(confirmed);
    setRequest(null);
    dialog.current?.close?.();
  }
  return (
    <dialog
      ref={dialog}
      className="confirm-dialog"
      onCancel={(event) => {
        event.preventDefault();
        answer(false);
      }}
    >
      {request && (
        <>
          <p>{request.message}</p>
          <div className="confirm-actions">
            <button type="button" className="secondary" onClick={() => answer(false)}>
              取消
            </button>
            <button type="button" onClick={() => answer(true)}>
              {request.confirmLabel}
            </button>
          </div>
        </>
      )}
    </dialog>
  );
}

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

/** An error for the operator. A raw network error behind it shows under 詳細, for whoever has to fix it. */
export function ErrorText({ children }: { children: ReactNode }) {
  if (!children) return null;
  const raw = typeof children === "string" ? rawErrorDetail(children) : "";
  return (
    <div role="alert" className="error">
      {children}
      {raw && (
        <details className="error-detail">
          <summary>詳細</summary>
          <code>{raw}</code>
        </details>
      )}
    </div>
  );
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
