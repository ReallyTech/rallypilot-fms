import type { LiveScore, MatchState } from "../../field";
import { ErrorText } from "../../ui";
import type { PanelQueue } from "./queue";

export const allianceLabels = { red: "紅方", blue: "藍方" };

export const stageLabels: Record<MatchState["stage"], string> = {
  none: "等待比賽",
  playing: "比賽進行中",
  review: "賽後審查",
  committed: "已提交，等待公布",
  finished: "測試賽結束",
};

export function canEditScore(match: MatchState): boolean {
  return match.score.open && ["playing", "review", "finished"].includes(match.stage);
}

export function teamsOf(match: MatchState | undefined, alliance: "red" | "blue"): number[] {
  const offset = alliance === "red" ? 0 : 3;
  return match?.match?.teams.slice(offset, offset + 3) ?? [];
}

export function ConnectionWarning({ connected }: { connected: boolean }) {
  if (connected) {
    return null;
  }
  return (
    <p role="alert" className="tablet-warning">
      即時連線中斷，數字可能已過時。請恢復連線後核對分數。
    </p>
  );
}

export function QueueStatus({ queue }: { queue: PanelQueue }) {
  return (
    <>
      {queue.pending > 0 && <p role="status">尚有 {queue.pending} 筆操作正在依序送出</p>}
      {queue.errors.map((error, index) => (
        <ErrorText key={index}>{error}</ErrorText>
      ))}
      {queue.errors.length > 0 && (
        <button type="button" className="secondary" onClick={queue.clearErrors}>
          清除錯誤訊息
        </button>
      )}
    </>
  );
}

export function ConfirmationStatus({ score }: { score: LiveScore }) {
  if (score.confirmed) {
    return (
      <p role="status" className="tablet-confirmed">
        主裁判已確認：{score.confirmedBy}
      </p>
    );
  }
  return (
    <p role="status" className="tablet-warning">
      尚未確認分數；任何修改都會清除先前的確認。
    </p>
  );
}
