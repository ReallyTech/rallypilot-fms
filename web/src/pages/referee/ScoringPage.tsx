import { apiSend } from "../../api";
import { useField, type AllianceName } from "../../field";
import { useQueryParam } from "../../router";
import { seasonScreens } from "../../seasons";
import { Card, ErrorText } from "../../ui";
import {
  ConfirmationStatus,
  ConnectionWarning,
  QueueStatus,
  allianceLabels,
  canEditScore,
  stageLabels,
  teamsOf,
} from "./common";
import { usePanelQueue } from "./queue";
import "./tablet.css";

const alliances: AllianceName[] = ["red", "blue"];

/** One alliance's scoring on a tablet beside the field. */
export function ScoringPage() {
  const { snapshot, match, connected } = useField();
  const [selected, setSelected] = useQueryParam("alliance", "red");
  const alliance: AllianceName = selected === "blue" ? "blue" : "red";
  const queue = usePanelQueue();
  const screens = seasonScreens(match?.score.seasonId);

  return (
    <div className={`referee-tablet alliance-${alliance}`}>
      <ConnectionWarning connected={connected} />
      <div className="tablet-buttons" role="group" aria-label="選擇聯盟">
        {alliances.map((name) => (
          <button
            key={name}
            className="secondary"
            aria-pressed={alliance === name}
            onClick={() => setSelected(name)}
          >
            {allianceLabels[name]}
          </button>
        ))}
      </div>
      {!match?.score.open ? (
        <Card title="等待比賽">
          <p>尚未開放計分，請等待載入比賽。</p>
        </Card>
      ) : (
        <>
          <Card
            title={`${match.match?.label ?? match.score.matchKey ?? "比賽"}・${allianceLabels[alliance]}`}
          >
            <div className="tablet-scoreline">
              <strong>{match.score[alliance].score} 分</strong>
              <span>{snapshot?.secondsRemaining ?? "—"} 秒</span>
            </div>
            <p>{stageLabels[match.stage]}</p>
            <ConfirmationStatus score={match.score} />
          </Card>
          <QueueStatus queue={queue} />
          {screens ? (
            <fieldset disabled={!canEditScore(match)}>
              <screens.TabletPanel
                key={`${match.score.matchKey}-${match.playNumber}-${alliance}`}
                alliance={alliance}
                score={match.score}
                teams={teamsOf(match, alliance)}
                busy={false}
                phase={snapshot?.phase}
                send={(command, args) =>
                  queue.enqueue(() => apiSend("POST", "/api/v1/match/score", { command, alliance, args }))
                }
              />
            </fieldset>
          ) : (
            <ErrorText>此賽季尚無計分面板。</ErrorText>
          )}
        </>
      )}
    </div>
  );
}
