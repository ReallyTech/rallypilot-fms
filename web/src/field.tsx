import { createContext, useContext, useEffect, useState, type ReactNode } from "react";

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
  red: AllianceTotals;
  blue: AllianceTotals;
  confirmed: boolean;
  confirmedBy?: string;
  panels?: Record<AllianceName, PanelCount>;
}

export interface MatchState {
  stage: "none" | "playing" | "review" | "committed" | "finished";
  match?: { key: string; label: string; teams: number[] };
  playNumber?: number;
  score: LiveScore;
  schedule?: ScheduleStatus;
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
}

const reconnectDelayMs = 1000;

const FieldStreamContext = createContext<FieldStream>({ snapshot: null, connected: false });

/** Follows the field broadcast, reconnecting for as long as the page is open. */
export function FieldStreamProvider({ children }: { children: ReactNode }) {
  const [stream, setStream] = useState<FieldStream>({ snapshot: null, connected: false });

  useEffect(() => {
    let socket: WebSocket | null = null;
    let timer: number | undefined;
    let closed = false;

    function connect() {
      const scheme = location.protocol === "https:" ? "wss:" : "ws:";
      socket = new WebSocket(`${scheme}//${location.host}/api/v1/field/stream`);
      socket.onopen = () => setStream((current) => ({ ...current, connected: true }));
      socket.onmessage = (event) => {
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
      socket.onclose = () => {
        setStream((current) => ({ ...current, connected: false }));
        if (!closed) {
          timer = window.setTimeout(connect, reconnectDelayMs);
        }
      };
    }
    connect();

    return () => {
      closed = true;
      window.clearTimeout(timer);
      socket?.close();
    };
  }, []);

  return <FieldStreamContext.Provider value={stream}>{children}</FieldStreamContext.Provider>;
}

export function useField(): FieldStream {
  return useContext(FieldStreamContext);
}
