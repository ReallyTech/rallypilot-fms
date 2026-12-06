import { useCallback, useEffect, useRef, useState } from "react";
import type { AllianceName, FieldSnapshot, MatchState } from "../../field";
import { phaseLabel } from "../../phaseLabels";
import { ErrorText } from "../../ui";
import type { PanelQueue } from "./queue";
import { translate } from "../../messages";
import { matchName } from "../../matchName";

export const allianceLabels = { red: "紅方", blue: "藍方" };

export const stageLabels: Record<MatchState["stage"], string> = {
  none: "等待比賽",
  playing: "比賽中",
  review: "賽後",
  committed: "已提交，等待公布",
  finished: "測試賽結束",
};

/** Whether a card can be given: not once the head referee has confirmed the score. */
export function canGiveCard(match: MatchState): boolean {
  return match.score.open && !match.score.confirmed && ["playing", "review", "finished"].includes(match.stage);
}

/** Whether the match is loaded but has not started, when nothing scores yet. */
export function beforeStart(match: MatchState | undefined, snapshot: FieldSnapshot | null): boolean {
  return match?.stage === "playing" && snapshot?.state !== "running";
}

/** Whether scoring and fouls take changes: from the start until the head referee confirms. */
export function canEditScore(match: MatchState, snapshot: FieldSnapshot | null): boolean {
  return canGiveCard(match) && !beforeStart(match, snapshot);
}

/** Says why the score buttons are off before the match. */
export function BeforeStartHint({ match, snapshot }: { match: MatchState | undefined; snapshot: FieldSnapshot | null }) {
  if (!beforeStart(match, snapshot)) {
    return null;
  }
  return <p className="panel-hint">比賽開始後才能記分和記犯規。</p>;
}

export function teamsOf(match: MatchState | undefined, alliance: AllianceName): number[] {
  const offset = alliance === "red" ? 0 : 3;
  return match?.match?.teams.slice(offset, offset + 3) ?? [];
}

/** Minutes and seconds, the way the field clock shows them. */
export function clockText(seconds: number): string {
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
}

/** The coloured strip across the top of every panel: who it is for, the match and the clock. */
export function PanelBanner({
  title,
  snapshot,
  match,
  sides,
}: {
  title: string;
  snapshot: FieldSnapshot | null;
  match: MatchState | undefined;
  /** The switch that swaps red and blue left and right on this tablet. */
  sides?: { flipped: boolean; toggleFlipped: () => void };
}) {
  const running = snapshot?.state === "running";
  return (
    <header className="panel-banner">
      <span>
        {title} <small>{match?.match ? matchName(match.match) : "未載入比賽"}</small>
        {sides && (
          <button
            type="button"
            className={sides.flipped ? "panel-flip on" : "panel-flip"}
            aria-pressed={sides.flipped}
            title="這台平板站在計分桌對面時，把紅藍左右對調"
            onClick={sides.toggleFlipped}
          >
            左右翻轉
          </button>
        )}
      </span>
      <span className="panel-clock">
        {clockText(snapshot?.secondsRemaining ?? 0)}{" "}
        <small>
          {running && snapshot?.phase
            ? phaseLabel(snapshot.phase)
            : match?.stage === "playing"
              ? "賽前"
              : match?.stage === "review" && match.score.confirmed
                ? "主裁判已確認・不能修改"
                : snapshot?.aborted && match?.stage === "review"
                  ? "已中止・賽後審查"
                  : stageLabels[match?.stage ?? "none"]}
        </small>
      </span>
    </header>
  );
}

/** The scoring panel's own connection; the console banner covers the field stream. */
export function ConnectionWarning({ connected }: { connected: boolean }) {
  if (connected) {
    return null;
  }
  return (
    <p role="alert" className="panel-warning">
      即時連線中斷，數字可能已過時。請恢復連線後核對分數。
    </p>
  );
}

export function QueueStatus({ queue }: { queue: PanelQueue }) {
  if (queue.pending === 0 && queue.errors.length === 0) {
    return null;
  }
  return (
    <div className="panel-queue">
      {queue.pending > 0 && <p role="status">尚有 {queue.pending} 筆操作正在依序送出</p>}
      {queue.errors.map((error, index) => (
        <ErrorText key={index}>{error}</ErrorText>
      ))}
      {queue.errors.length > 0 && (
        <button type="button" onClick={queue.clearErrors}>
          清除錯誤訊息
        </button>
      )}
    </div>
  );
}

const panelReconnectMs = 1000;

export interface ScoringPanelLink {
  /** The server counts this tablet, so the match waits for it. */
  connected: boolean;
  submitted: boolean;
  error: string;
  submit: () => void;
}

/**
 * Registers this tablet as one of its alliance's scoring panels for as long as the
 * page is open, as Cheesy Arena does. The match cannot be committed until every
 * connected panel has submitted; closing the page stops it being waited for.
 */
export function useScoringPanel(alliance: AllianceName): ScoringPanelLink {
  const socket = useRef<WebSocket | null>(null);
  const [connected, setConnected] = useState(false);
  const [submitted, setSubmitted] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    let stopped = false;
    let retry: number | undefined;
    function connect() {
      const scheme = location.protocol === "https:" ? "wss:" : "ws:";
      const next = new WebSocket(`${scheme}//${location.host}/api/v1/match/scoring-panel?alliance=${alliance}`);
      socket.current = next;
      next.onopen = () => setConnected(true);
      next.onmessage = (message) => {
        const reply = JSON.parse(String(message.data)) as { submitted: boolean; error?: string };
        setSubmitted(reply.submitted);
        setError(translate(reply.error));
      };
      next.onclose = () => {
        setConnected(false);
        setSubmitted(false);
        if (!stopped) retry = window.setTimeout(connect, panelReconnectMs);
      };
    }
    connect();
    return () => {
      stopped = true;
      window.clearTimeout(retry);
      socket.current?.close();
    };
  }, [alliance]);

  const submit = useCallback(() => {
    socket.current?.send(JSON.stringify({ command: "submit" }));
  }, []);

  return { connected, submitted, error, submit };
}
