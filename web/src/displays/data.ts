import { useEffect, useState } from "react";

const defaultRefreshMs = 5000;
const millisecondsPerSecond = 1000;

/** A team's public record, as the teams list and matchLoad send it. */
export interface Team {
  number: number;
  name: string;
  nickname?: string;
  schoolName?: string;
  city?: string;
  stateProv?: string;
  country?: string;
  robotName?: string;
  rookieYear?: number;
}

export interface ScheduledMatch {
  key: string;
  type: string;
  number: number;
  label: string;
  teams: number[];
  scheduledTime: number;
  winner?: string;
  hidden?: boolean;
  redSeed?: number;
  blueSeed?: number;
  /** The playoff contest a playoff match belongs to. */
  setKey?: string;
  /** Per station: the team plays as a surrogate and its result does not count for it. */
  surrogates?: boolean[];
}

export interface Ranking {
  team: number;
  rank: number;
  rankingScore: number;
  wins: number;
  losses: number;
  ties: number;
  played: number;
  /** The season's tiebreak averages, keyed by RankingColumn.key. */
  averages?: Record<string, number>;
}

/** A tiebreak the season ranks by after ranking score, as the game manual lists them. */
export interface RankingColumn {
  key: string;
  label: string;
  short: string;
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

/** What Nexus for FRC shows teams: now queuing, announcements, queue times and pits. */
export interface NexusPublic {
  enabled: boolean;
  nowQueuing?: string;
  announcements: { id: string; text: string; postedTime: number }[];
  /** Keyed by FMS match key. */
  queue: Record<string, { status: string; estimatedQueueTime?: number }>;
  /** Team number to pit address. */
  pits: Record<string, string>;
}

const noNexus: NexusPublic = { enabled: false, announcements: [], queue: {}, pits: {} };
const nexusRefreshMs = 15000;

export const useNexus = () => usePublic("/api/v1/nexus/public", noNexus, nexusRefreshMs);

const noTeams = { teams: [] as Team[] };
const noRankings = { rankings: [] as Ranking[] };
const noMatches = { matches: [] as ScheduledMatch[] };

const blueOnLeft = { redOnLeft: false };
const orientationRefreshMs = 30000;

/** True when the event puts red on the left, as seen from the scoring table. */
export const useRedOnLeft = () => usePublic("/api/v1/event", blueOnLeft, orientationRefreshMs).redOnLeft;

const noSeason = { seasonId: "" };
const noSeasons = { seasons: [] as { info: { id: string; rankingColumns?: RankingColumn[] } }[] };
const seasonRefreshMs = 30000;

const noEventName = { name: "" };

/** The event name from the event settings, for screen headers. */
export const useEventName = () => usePublic("/api/v1/event", noEventName, seasonRefreshMs).name;

/** The event's tiebreak columns, in the order the game manual breaks ties. */
export function useRankingColumns(): RankingColumn[] {
  const { seasonId } = usePublic("/api/v1/event", noSeason, seasonRefreshMs);
  const { seasons } = usePublic("/api/v1/seasons", noSeasons, seasonRefreshMs);
  return seasons.find((season) => season.info.id === seasonId)?.info.rankingColumns ?? [];
}

export const useTeams = () => usePublic("/api/v1/teams", noTeams).teams;
export const useRankings = () => usePublic("/api/v1/rankings", noRankings).rankings;
export const useSchedule = () => usePublic("/api/v1/matches", noMatches).matches;

/**
 * Seconds until a server time, measured against the server's own clock so a display
 * machine with the wrong time still counts down correctly.
 */
export function useSecondsUntil(endsAtMs: number | undefined, serverNow: number): number {
  return endsAtMs ? Math.max(0, Math.ceil((endsAtMs - serverNow) / millisecondsPerSecond)) : 0;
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
