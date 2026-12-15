import { useEffect, useState } from "react";
import { apiSend } from "../../api";
import { useField, type AllianceName } from "../../field";
import { seasonScreens } from "../../seasons";
import { ErrorText } from "../../ui";
import { FoulButtons } from "./Fouls";
import {
  BeforeStartHint,
  ConnectionWarning,
  PanelBanner,
  QueueStatus,
  allianceLabels,
  canEditScore,
  teamsOf,
  useScoringPanel,
} from "./common";
import { usePanelQueue } from "./queue";
import { useAllianceSides } from "../../sides";
import "./tablet.css";

export function RedScoringPage() {
  return <ScoringPage alliance="red" />;
}

export function BlueScoringPage() {
  return <ScoringPage alliance="blue" />;
}

/** One alliance's scorer: the game's scoring, a foul dialog and submitting after the match. */
function ScoringPage({ alliance }: { alliance: AllianceName }) {
  const { snapshot, match } = useField();
  const queue = usePanelQueue();
  const panel = useScoringPanel(alliance);
  const [foulsOpen, setFoulsOpen] = useState(false);
  const sides = useAllianceSides();
  const screens = seasonScreens(match?.score.seasonId);
  const matchId = `${match?.score.matchKey}-${match?.playNumber}`;
  const send = (body: Record<string, unknown>) => queue.enqueue(() => apiSend("POST", "/api/v1/match/score", body));
  const canSubmit = match?.stage === "review" && panel.connected && !panel.submitted;

  return (
    <div className={`panel-tablet ${alliance}`}>
      <PanelBanner title={`${allianceLabels[alliance]}記分`} snapshot={snapshot} match={match} sides={sides} />
      <ConnectionWarning connected={panel.connected} />
      <QueueStatus queue={queue} />
      <ErrorText>{panel.error}</ErrorText>
      <BeforeStartHint match={match} snapshot={snapshot} />
      {!match?.score.open ? (
        <p className="panel-waiting">尚未開放計分，請等待載入比賽。</p>
      ) : screens ? (
        <fieldset className="panel-body" disabled={!canEditScore(match, snapshot)}>
          <screens.TabletPanel
            key={`${matchId}-${alliance}`}
            alliance={alliance}
            score={match.score}
            teams={teamsOf(match, alliance)}
            busy={false}
            phase={snapshot?.state === "running" ? snapshot.phase : undefined}
            phaseSecondsRemaining={snapshot?.phaseSecondsRemaining}
            stage={match.stage}
            send={(command, args) => send({ command, alliance, args })}
          />
        </fieldset>
      ) : (
        <ErrorText>此賽季尚無計分面板。</ErrorText>
      )}
      <div className="panel-actions">
        <button
          type="button"
          className="panel-fouls"
          disabled={!match || !canEditScore(match, snapshot)}
          onClick={() => setFoulsOpen(true)}
        >
          犯規
        </button>
        {/* Once sent, the button reads as a success, not as a greyed-out button. */}
        <button
          type="button"
          className={panel.submitted ? "panel-commit submitted" : "panel-commit"}
          disabled={!canSubmit}
          onClick={panel.submit}
        >
          {panel.submitted ? "✓ 已送出記分" : match?.stage === "review" ? "送出記分" : "送出記分（賽後啟用）"}
        </button>
      </div>
      {foulsOpen && match && (
        <FoulDialog key={matchId} sides={sides.sides} matchFouls={match.score.foulList ?? []} send={send} onClose={() => setFoulsOpen(false)} />
      )}
    </div>
  );
}

/** Lets a scorer call a foul they saw; the referees fill in the details. */
function FoulDialog({
  sides,
  matchFouls,
  send,
  onClose,
}: {
  sides: AllianceName[];
  matchFouls: { alliance: AllianceName; major: boolean }[];
  send: (body: Record<string, unknown>) => void;
  onClose: () => void;
}) {
  // How many of each kind this tablet called, counted here as Cheesy Arena does.
  const [mine, setMine] = useState<Record<string, number>>({});
  useEffect(() => {
    const close = (event: KeyboardEvent) => event.key === "Escape" && onClose();
    window.addEventListener("keydown", close);
    return () => window.removeEventListener("keydown", close);
  }, [onClose]);

  const kind = (alliance: AllianceName, major: boolean) => `${alliance}-${major}`;
  return (
    <div className="panel-dialog-scrim" onClick={onClose}>
      <div className="panel-dialog" role="dialog" aria-label="新增犯規" onClick={(event) => event.stopPropagation()}>
        <h3>新增犯規</h3>
        <FoulButtons
          sides={sides}
          send={(body) => {
            const key = kind(body.alliance as AllianceName, Boolean(body.major));
            setMine((counts) => ({ ...counts, [key]: (counts[key] ?? 0) + 1 }));
            send(body);
          }}
          caption={(alliance, major) =>
            `${major ? "重大" : "一般"}・我記 ${mine[kind(alliance, major)] ?? 0} / 全部 ${
              matchFouls.filter((foul) => foul.alliance === alliance && foul.major === major).length
            }`
          }
        />
        <button type="button" className="panel-fouls" onClick={onClose}>
          關閉
        </button>
      </div>
    </div>
  );
}
