import { useEffect, useState } from "react";

const teamsChangedEvent = "rallypilot:teams-changed";

/** Tells pages that read the team list, such as the wizard's step checks, that it changed. */
export function announceTeamsChanged() {
  window.dispatchEvent(new Event(teamsChangedEvent));
}

/** A number that goes up each time the team list changes, for effects to depend on. */
export function useTeamsRevision(): number {
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    const bump = () => setRevision((current) => current + 1);
    window.addEventListener(teamsChangedEvent, bump);
    return () => window.removeEventListener(teamsChangedEvent, bump);
  }, []);
  return revision;
}
