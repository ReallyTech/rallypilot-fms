import { useEffect, useState } from "react";
import type { FieldSnapshot } from "../field";

const defaultRefreshMs = 5000;
const tickMs = 250;
const millisecondsPerSecond = 1000;

export interface Team {
  number: number;
  name: string;
  schoolName?: string;
  rookieYear?: number;
}

export interface ScheduledMatch {
  key: string;
  type: string;
  label: string;
  teams: number[];
  scheduledTime: number;
  winner?: string;
  hidden?: boolean;
  redSeed?: number;
  blueSeed?: number;
}

export interface Ranking {
  team: number;
  rank: number;
  rankingScore: number;
  wins: number;
  losses: number;
  ties: number;
  played: number;
}

/**
 * Follows a public read. Each screen asks only for what it shows, so a screen idling
 * on a keyed background adds nothing to the field network. A failed read keeps the last
 * data: a screen should go stale rather than blank in front of an audience.
 */
export function usePublic<Value>(path: string | null, initial: Value, refreshMs = defaultRefreshMs): Value {
  const [value, setValue] = useState(initial);
  useEffect(() => {
    if (!path) {
      setValue(initial);
      return undefined;
    }
    let active = true;
    const refresh = () =>
      fetch(path)
        .then((response) => (response.ok ? response.json() : null))
        .then((data) => {
          if (active && data) {
            setValue(data);
          }
        })
        .catch(() => undefined);
    void refresh();
    const timer = window.setInterval(refresh, refreshMs);
    return () => {
      active = false;
      window.clearInterval(timer);
    };
    // The initial value is only the starting point, not an input.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [path, refreshMs]);
  return value;
}

const noTeams = { teams: [] as Team[] };
const noRankings = { rankings: [] as Ranking[] };
const noMatches = { matches: [] as ScheduledMatch[] };

const blueOnLeft = { redOnLeft: false };
const orientationRefreshMs = 30000;

/** True when the event puts red on the left, as seen from the scoring table. */
export const useRedOnLeft = () => usePublic("/api/v1/event", blueOnLeft, orientationRefreshMs).redOnLeft;

export const useTeams = () => usePublic("/api/v1/teams", noTeams).teams;
export const useRankings = () => usePublic("/api/v1/rankings", noRankings).rankings;
export const useSchedule = () => usePublic("/api/v1/matches", noMatches).matches;

/**
 * Seconds until a server time, measured against the server's own clock so a display
 * machine with the wrong time still counts down correctly.
 */
export function useSecondsUntil(endsAtMs: number | undefined, snapshot: FieldSnapshot | null): number {
  const [localNow, setLocalNow] = useState(() => Date.now());
  useEffect(() => {
    if (!endsAtMs) {
      return undefined;
    }
    const timer = window.setInterval(() => setLocalNow(Date.now()), tickMs);
    return () => window.clearInterval(timer);
  }, [endsAtMs]);
  const [clock, setClock] = useState({ serverMs: 0, localMs: 0 });
  useEffect(() => {
    if (snapshot?.serverTimeMs) {
      setClock({ serverMs: snapshot.serverTimeMs, localMs: Date.now() });
    }
  }, [snapshot?.serverTimeMs]);
  if (!endsAtMs) {
    return 0;
  }
  const serverNow = clock.serverMs ? clock.serverMs + (localNow - clock.localMs) : localNow;
  return Math.max(0, Math.ceil((endsAtMs - serverNow) / millisecondsPerSecond));
}

/** Increases steadily, for screens that rotate or page. */
export function useTicker(periodSeconds: number): number {
  const [count, setCount] = useState(0);
  useEffect(() => {
    const timer = window.setInterval(() => setCount((current) => current + 1), periodSeconds * millisecondsPerSecond);
    return () => window.clearInterval(timer);
  }, [periodSeconds]);
  return count;
}

export function formatClock(totalSeconds: number): string {
  const minutes = Math.floor(totalSeconds / 60);
  const seconds = totalSeconds % 60;
  return `${minutes}:${String(seconds).padStart(2, "0")}`;
}

/** The teams on one side of a six-station lineup. */
export function sideTeams(teams: number[], side: "red" | "blue"): number[] {
  return side === "red" ? teams.slice(0, 3) : teams.slice(3, 6);
}
