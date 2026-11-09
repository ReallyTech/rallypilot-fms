import { useEffect, useState } from "react";

export type FieldState = "idle" | "pre_start" | "prestarting" | "prestarted" | "running" | "post_match";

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
  link: {
    ds: boolean;
    radio: boolean;
    rio: boolean;
    robot: boolean;
    batteryVolts: number;
    tripTimeMs: number;
    missedPackets: number;
    wrongStation?: string;
  };
}

export interface FieldSnapshot {
  revision: number;
  state: FieldState;
  phase?: string;
  matchType?: string;
  matchNumber: number;
  secondsRemaining: number;
  aborted: boolean;
  networkError?: string;
  fieldEStop: boolean;
  canStart: boolean;
  startConditions: Condition[];
  dsService: { ready: boolean; error?: string };
  stations: StationSnapshot[];
}

const reconnectDelayMs = 1000;

/** Follows the field broadcast, reconnecting for as long as the page is open. */
export function useFieldStream(): { snapshot: FieldSnapshot | null; connected: boolean } {
  const [snapshot, setSnapshot] = useState<FieldSnapshot | null>(null);
  const [connected, setConnected] = useState(false);

  useEffect(() => {
    let socket: WebSocket | null = null;
    let timer: number | undefined;
    let closed = false;

    function connect() {
      const scheme = location.protocol === "https:" ? "wss:" : "ws:";
      socket = new WebSocket(`${scheme}//${location.host}/api/v1/field/stream`);
      socket.onopen = () => setConnected(true);
      socket.onmessage = (event) => {
        const message = JSON.parse(event.data);
        if (message.version === 1 && message.type === "snapshot") {
          setSnapshot(message.snapshot);
        }
      };
      socket.onclose = () => {
        setConnected(false);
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

  return { snapshot, connected };
}
