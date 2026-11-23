import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import type { AllianceName, AllianceTotals, FieldState, Presentation } from "../field";
import type { ScheduledMatch, Team } from "./data";
import type { ManagedDisplay } from "./ManagedScreen";

/** How often a countdown redraws against the server clock. */
const clockTickMs = 250;

export type AudienceModeTopic = Pick<Presentation, "audience" | "message" | "resultMatchKey" | "break" | "station">;

export interface PlayoffSeries {
  redWins: number;
  blueWins: number;
  /** Absent on a posted result; one for a single-match contest. */
  winsRequired?: number;
}

/** One station of the loaded match. An empty station has no team. */
export interface MatchLoadStation {
  station: string;
  team: Team | null;
  rank: number;
  /** The team holds a yellow card from an earlier match, so another one turns red. */
  yellowCard?: boolean;
}

export interface MatchLoadTopic {
  match: {
    key: string;
    type: string;
    label: string;
    redSeed: number;
    blueSeed: number;
  } | null;
  /** Always six, in R1, R2, R3, B1, B2, B3 order. */
  stations: MatchLoadStation[];
  series: PlayoffSeries | null;
  test: boolean;
}

export interface MatchTimeTopic {
  state: FieldState;
  phase: string;
  secondsRemaining: number;
}

type PublicAllianceScore = Pick<AllianceTotals, "score" | "matchPoints" | "foulPoints" | "details">;

export interface RealtimeScoreTopic {
  matchKey: string;
  seasonId: string;
  red: PublicAllianceScore;
  blue: PublicAllianceScore;
  state: unknown;
  cards: Record<string, string>;
}

export interface ScorePostedTopic {
  match: ScheduledMatch;
  totals: Record<AllianceName, AllianceTotals>;
  cards: Record<string, string>;
  rankChanges: { team: number; before: number; after: number }[];
  tiebreakReason: string;
  series: PlayoffSeries | null;
}

export interface AllianceSelectionTopic {
  active: boolean;
  complete: boolean;
  teamsPerAlliance: number;
  alliances: { seed: number; picks: number[] }[];
  currentSeed: number;
  round: number;
  available: { team: number; rank: number; declined: boolean }[];
  timerEndsAtMs: number;
}

export type LowerThirdTopic = Presentation["lowerThird"];

export interface PlaySoundEvent {
  sound: "auto" | "teleop" | "endgame" | "matchEnd" | "abort";
}

/** Everything a display connection sends: device instructions and topic frames alike. */
export interface DisplayMessage {
  type: string;
  seq?: number;
  data?: unknown;
  serverTimeMs?: number;
  ip?: string;
  display?: ManagedDisplay;
}

interface TopicValues {
  audienceMode?: AudienceModeTopic;
  matchLoad?: MatchLoadTopic;
  matchTime?: MatchTimeTopic;
  realtimeScore?: RealtimeScoreTopic;
  scorePosted?: ScorePostedTopic;
  allianceSelection?: AllianceSelectionTopic;
  lowerThird?: LowerThirdTopic;
}

interface ServerClock {
  serverMs: number;
  localMs: number;
}

interface TopicConnection {
  receive: (message: DisplayMessage) => void;
  /** Forgets sequence numbers when a connection opens; a restarted server counts from one again. */
  resetSequences: () => void;
  listenForSounds: (handler: (event: PlaySoundEvent) => void) => () => void;
  clock: ServerClock;
}

const TopicValuesContext = createContext<TopicValues>({});
const TopicConnectionContext = createContext<TopicConnection | null>(null);

/**
 * Holds the latest value of every topic. A lost connection keeps the last values:
 * a screen should go stale rather than blank in front of an audience, and the
 * reconnect replaces them all.
 */
export function DisplayTopicsProvider({ children }: { children: ReactNode }) {
  const [values, setValues] = useState<TopicValues>({});
  const [clock, setClock] = useState<ServerClock>(() => ({ serverMs: Date.now(), localMs: Date.now() }));
  const lastSequences = useRef<Record<string, number>>({});
  const soundListeners = useRef(new Set<(event: PlaySoundEvent) => void>());

  const resetSequences = useCallback(() => {
    lastSequences.current = {};
  }, []);

  const listenForSounds = useCallback((handler: (event: PlaySoundEvent) => void) => {
    soundListeners.current.add(handler);
    return () => {
      soundListeners.current.delete(handler);
    };
  }, []);

  const receive = useCallback((message: DisplayMessage) => {
    if (message.serverTimeMs) {
      setClock({ serverMs: message.serverTimeMs, localMs: Date.now() });
    }
    if (typeof message.seq !== "number") {
      return;
    }
    const lastSequence = lastSequences.current[message.type] ?? 0;
    if (message.seq <= lastSequence) {
      return;
    }
    lastSequences.current[message.type] = message.seq;
    if (message.type === "playSound") {
      soundListeners.current.forEach((handler) => handler(message.data as PlaySoundEvent));
      return;
    }
    setValues((current) => ({ ...current, [message.type]: message.data ?? undefined }));
  }, []);

  const connection = useMemo(
    () => ({ receive, resetSequences, listenForSounds, clock }),
    [receive, resetSequences, listenForSounds, clock],
  );
  return (
    <TopicConnectionContext.Provider value={connection}>
      <TopicValuesContext.Provider value={values}>{children}</TopicValuesContext.Provider>
    </TopicConnectionContext.Provider>
  );
}

export function useTopicConnection(): TopicConnection {
  const connection = useContext(TopicConnectionContext);
  if (!connection) {
    throw new Error("useTopicConnection needs a DisplayTopicsProvider");
  }
  return connection;
}

export const useAudienceMode = () => useContext(TopicValuesContext).audienceMode;
export const useMatchLoad = () => useContext(TopicValuesContext).matchLoad;
export const useMatchTime = () => useContext(TopicValuesContext).matchTime;
export const useRealtimeScore = () => useContext(TopicValuesContext).realtimeScore;
export const useScorePosted = () => useContext(TopicValuesContext).scorePosted;
export const useAllianceSelection = () => useContext(TopicValuesContext).allianceSelection;
export const useLowerThird = () => useContext(TopicValuesContext).lowerThird;

/** Calls handler for each sound event; events are never stored, so a late screen plays nothing. */
export function usePlaySound(handler: (event: PlaySoundEvent) => void) {
  const { listenForSounds } = useTopicConnection();
  const latestHandler = useRef(handler);
  latestHandler.current = handler;
  useEffect(() => listenForSounds((event) => latestHandler.current(event)), [listenForSounds]);
}

/** The server's current time, so a display with the wrong clock still counts down correctly. */
export function useServerNow(): number {
  const { clock } = useTopicConnection();
  const [localNow, setLocalNow] = useState(Date.now);
  useEffect(() => {
    const timer = window.setInterval(() => setLocalNow(Date.now()), clockTickMs);
    return () => window.clearInterval(timer);
  }, []);
  return clock.serverMs + Math.max(0, localNow - clock.localMs);
}

/** The team records of the loaded match, for TeamCard. */
export function stationTeams(loaded: MatchLoadTopic | undefined): Team[] {
  return (loaded?.stations ?? []).flatMap((station) => (station.team ? [station.team] : []));
}

/** The six team numbers of the loaded match; an empty station is 0. */
export function stationNumbers(loaded: MatchLoadTopic | undefined): number[] {
  return (loaded?.stations ?? []).map((station) => station.team?.number ?? 0);
}

export function parseDisplayMessage(text: string): DisplayMessage {
  return JSON.parse(text) as DisplayMessage;
}
