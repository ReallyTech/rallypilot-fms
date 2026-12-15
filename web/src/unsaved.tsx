import { useEffect, useId, useState } from "react";

/**
 * Forms with changes not yet saved, so the wizard can mark its step. Nothing asks
 * before leaving: the form marks itself, and the operator decides.
 */
const unsavedForms = new Set<string>();
const listeners = new Set<() => void>();

function announce() {
  for (const listener of listeners) listener();
}

/** Whether current differs from what was last saved, kept in the shared list while it does. */
export function useUnsaved(saved: unknown, current: unknown): boolean {
  const id = useId();
  const dirty = saved !== null && saved !== undefined && JSON.stringify(saved) !== JSON.stringify(current);
  useEffect(() => {
    if (!dirty) return;
    unsavedForms.add(id);
    announce();
    return () => {
      unsavedForms.delete(id);
      announce();
    };
  }, [id, dirty]);
  return dirty;
}

/** Whether any form on screen has changes not yet saved. */
export function useAnyUnsaved(): boolean {
  const [any, setAny] = useState(unsavedForms.size > 0);
  useEffect(() => {
    const listener = () => setAny(unsavedForms.size > 0);
    listeners.add(listener);
    listener();
    return () => {
      listeners.delete(listener);
    };
  }, []);
  return any;
}

/** The mark beside a save button while its form has unsaved changes. */
export function UnsavedMark({ dirty }: { dirty: boolean }) {
  return dirty ? <span className="unsaved-mark">未儲存</span> : null;
}
