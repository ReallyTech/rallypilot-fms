import { apiSend } from "../../api";
import { useField } from "../../field";
import { FoulButtons, FoulList } from "./Fouls";
import { BeforeStartHint, PanelBanner, QueueStatus, canEditScore } from "./common";
import { usePanelQueue } from "./queue";
import { useAllianceSides } from "../../sides";
import "./tablet.css";

/** A referee's tablet: four buttons that call fouls, and the list to fill in afterwards. */
export function RefereePage() {
  const { snapshot, match } = useField();
  const queue = usePanelQueue();
  const send = (body: Record<string, unknown>) => queue.enqueue(() => apiSend("POST", "/api/v1/match/score", body));
  const editable = !!match && canEditScore(match, snapshot);
  const sides = useAllianceSides();

  return (
    <div className="panel-tablet neutral">
      <PanelBanner title="裁判" snapshot={snapshot} match={match} sides={sides} />
      <QueueStatus queue={queue} />
      {!match?.score.open ? (
        <p className="panel-waiting">尚未開放計分，請等待載入比賽。</p>
      ) : (
        <div className="panel-body referee-body">
          <BeforeStartHint match={match} snapshot={snapshot} />
          <FoulButtons sides={sides.sides} send={send} disabled={!editable} />
          <p className="panel-hint">先按按鈕記下犯規，隊伍和規則可以之後再補；按「一般／重大」可以切換。</p>
          <FoulList match={match} send={send} editable={editable} />
        </div>
      )}
    </div>
  );
}
