import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from "react";

export type FieldState = "idle" | "pre_start" | "running" | "post_match";

/** How far the field network is set up for the loaded teams; it never blocks a start. */
export type NetworkStatus = "configuring" | "ready" | "failed";

export interface Condition {
  code: string;
  station?: string;
  message: string;
}

export interface StationSnapshot {
  station: string;
  team: number;
  bypass: boolean;
  enabled: boolean;
  eStop: boolean;
  aStop: boolean;
  refereeEStop: boolean;
  buttons: { source: "none" | "node" | "plc" | "teamsign"; healthy: boolean };
  link: {
    ds: boolean;
    radio: boolean;
    rio: boolean;
    robot: boolean;
    batteryVolts: number;
    tripTimeMs: number;
    missedPackets: number;
    wrongStation?: string;
    dsReported: { valid: boolean; auto: boolean; teleop: boolean; enabled: boolean };
  };
}

export interface FieldSnapshot {
  revision: number;
  /** The server's clock, so countdowns are right on a machine with the wrong time. */
  serverTimeMs: number;
  state: FieldState;
  phase?: string;
  matchType?: string;
  matchNumber: number;
  secondsRemaining: number;
  /** Time left in the current phase of a running match; zero otherwise. */
  phaseSecondsRemaining?: number;
  aborted: boolean;
  /** Absent with no match loaded or a match without Driver Stations. */
  network?: NetworkStatus;
  networkError?: string;
  fieldEStop: boolean;
  fieldIO: {
    plcEnabled: boolean;
    plcHealthy: boolean;
    fieldReset: boolean;
    /** Field staff are called in to count and clear the field. */
    fieldVolunteers?: boolean;
    stack: { red: boolean; blue: boolean; orange: boolean; green: boolean; buzzer: boolean };
  };
  canStart: boolean;
  startConditions: Condition[];
  /** warning is a setup problem that does not stop the service, such as a missing field address. */
  dsService: { ready: boolean; error?: string; warning?: string };
  noDriverStations?: boolean;
  stations: StationSnapshot[];
}

/**
 * A bypassed station whose team has connected, most likely bypassed before it
 * arrived. The robot stays disabled for the whole match all the same.
 */
export function connectedButBypassed(station: StationSnapshot): boolean {
  return station.bypass && station.link.ds && station.link.robot;
}

/**
 * Why the running match keeps this robot disabled when nothing at the station asks
 * for it: a way of stopping the robot has stopped reporting. The robot is enabled
 * again as soon as it comes back, so this is only true while it is away.
 */
export function stopPathLost(snapshot: FieldSnapshot, station: StationSnapshot): string | null {
  if (snapshot.state !== "running" || station.team === 0 || station.bypass || station.eStop || station.aStop) return null;
  if (snapshot.fieldIO?.plcEnabled && !snapshot.fieldIO.plcHealthy) return "PLC 斷線";
  if (station.buttons && station.buttons.source !== "none" && !station.buttons.healthy) return "急停按鈕斷線";
  return null;
}

export type AllianceName = "red" | "blue";

export interface AllianceFouls {
  minor: number;
  major: number;
}

/** One foul called in a match. Team and rule are optional and filled in later. */
export interface Foul {
  id: number;
  alliance: AllianceName;
  major: boolean;
  team?: number;
  rule?: string;
  /** The account that called it. */
  calledBy?: string;
  /** Seconds into the match it was called; absent when called after the match. */
  matchSec?: number;
}

/** Scoring tablets connected for one alliance, and how many have submitted. */
export interface PanelCount {
  connected: number;
  submitted: number;
}

/** An alliance's final numbers. Details belong to the event's game. */
export interface AllianceTotals {
  matchPoints: number;
  foulPoints: number;
  score: number;
  bonusRP: number;
  rankingPoints: number;
  disqualified: boolean;
  noBonusRP: boolean;
  details: Record<string, unknown> | null;
}

/** The score of the match on the field. State belongs to the event's game. */
export interface LiveScore {
  open: boolean;
  matchKey?: string;
  seasonId?: string;
  ruleModule: boolean;
  state: unknown;
  fouls: Record<AllianceName, AllianceFouls>;
  foulList: Foul[] | null;
  cards: Record<string, string>;
  /** Teams of this match holding a yellow card from an earlier match; their next yellow is a red. */
  carried?: number[];
  red: AllianceTotals;
  blue: AllianceTotals;
  confirmed: boolean;
  confirmedBy?: string;
  panels?: Record<AllianceName, PanelCount>;
}

export interface MatchState {
  stage: "none" | "playing" | "review" | "committed" | "finished";
  match?: { key: string; label: string; type?: string; teams: number[]; redSeed?: number; blueSeed?: number };
  playNumber?: number;
  score: LiveScore;
  schedule?: ScheduleStatus;
  /** Staff only, while a playoff match is under review: who it goes to and why. */
  outcome?: { winner: "red" | "blue"; reason?: string };
}

/** How the event keeps to its schedule, worked out as Cheesy Arena does. */
export interface ScheduleStatus {
  cycleSeconds?: number;
  cycleDeltaSeconds?: number;
  latenessKnown: boolean;
  minutesLate?: number;
}

export type AudienceMode =
  | "blank"
  | "logo"
  | "logo_backdrop"
  | "preview"
  | "preview_half"
  | "match"
  | "results"
  | "bracket"
  | "rankings"
  | "alliance_selection"
  | "break"
  | "message";

export interface Presentation {
  revision: number;
  audience: AudienceMode;
  message: { title: string; subtitle: string };
  resultMatchKey?: string;
  lowerThird: { visible: boolean; title: string; subtitle: string };  break?: { endsAtMs: number; label: string; nextMatchKey?: string };
  /** What the driver station screens show. */
  station: StationMode;
}

export type StationMode = "match" | "break" | "logo" | "blank" | "field_reset" | "volunteers";

export interface FieldStream {
  snapshot: FieldSnapshot | null;
  match?: MatchState;
  presentation?: Presentation;
  connected: boolean;
  /**
   * Changes whenever saved results may have changed: the loaded match, its stage
   * or its play changes, or the stream reconnects after missing updates. Pages
   * that load schedules, results or rankings once reload when it changes.
   */
  resultsVersion: string;
}

const reconnectDelayMs = 1000;
/** The server sends at least once a second, so this much silence means the connection is gone. */
const silenceLimitMs = 3000;

const FieldStreamContext = createContext<FieldStream>({ snapshot: null, connected: false, resultsVersion: "" });

interface StreamMessage {
  snapshot: FieldSnapshot | null;
  match?: MatchState;
  presentation?: Presentation;
  connected: boolean;
}

/**
 * Follows the field broadcast, reconnecting for as long as the page is open.
 * A WebSocket keeps the login it was opened with, so the console mounts a new
 * provider for each signed-in account.
 */
export function FieldStreamProvider({ children }: { children: ReactNode }) {
  const [stream, setStream] = useState<StreamMessage>({ snapshot: null, connected: false });
  const [connections, setConnections] = useState(0);

  useEffect(() => {
    let socket: WebSocket | null = null;
    let reconnectTimer: number | undefined;
    let silenceTimer: number | undefined;
    let closed = false;

    function scheduleReconnect() {
      setStream((current) => ({ ...current, connected: false }));
      window.clearTimeout(silenceTimer);
      if (!closed) reconnectTimer = window.setTimeout(connect, reconnectDelayMs);
    }

    /** A connection that stops sending without closing is dropped and replaced. */
    function watchForSilence(current: WebSocket) {
      window.clearTimeout(silenceTimer);
      silenceTimer = window.setTimeout(() => {
        current.onclose = null;
        current.close();
        scheduleReconnect();
      }, silenceLimitMs);
    }

    function connect() {
      const scheme = location.protocol === "https:" ? "wss:" : "ws:";
      const current = new WebSocket(`${scheme}//${location.host}/api/v1/field/stream`);
      socket = current;
      current.onopen = () => {
        setConnections((count) => count + 1);
        setStream((previous) => ({ ...previous, connected: true }));
        watchForSilence(current);
      };
      current.onmessage = (event) => {
        watchForSilence(current);
        const message = JSON.parse(event.data);
        if (message.version === 1 && message.type === "snapshot") {
          setStream({
            snapshot: message.snapshot,
            match: message.match,
            presentation: message.presentation,
            connected: true,
          });
        }
      };
      current.onclose = scheduleReconnect;
    }
    connect();

    return () => {
      closed = true;
      window.clearTimeout(reconnectTimer);
      window.clearTimeout(silenceTimer);
      if (socket) socket.onclose = null;
      socket?.close();
    };
  }, []);

  const match = stream.match;
  const resultsVersion = [connections, match?.match?.key ?? "", match?.stage ?? "", match?.playNumber ?? ""].join("|");
  const value = useMemo(() => ({ ...stream, resultsVersion }), [stream, resultsVersion]);
  return <FieldStreamContext.Provider value={value}>{children}</FieldStreamContext.Provider>;
}

export function useField(): FieldStream {
  return useContext(FieldStreamContext);
}
