import { useEffect, useRef, useState } from "react";
import { apiGet, apiSend, fieldCommand } from "../../api";
import { connectedButBypassed, stopPathLost, useField, type FieldState, type MatchState } from "../../field";
import { seasonScreens } from "../../seasons";
import { askConfirm, ErrorText, useAction } from "../../ui";
import { FoulButtons, FoulList } from "./Fouls";
import { tiebreakText } from "../../playoffOutcome";
import {
  BeforeStartHint,
  PanelBanner,
  QueueStatus,
  allianceLabels,
  canEditScore,
  canGiveCard,
  teamsOf,
} from "./common";
import { usePanelQueue } from "./queue";
import "./tablet.css";
import { stationOrder, useAllianceSides } from "../../sides";

/** A tap moves a team's card one step along this list and back to none. */
const cardCycle = ["", "yellow", "red", "dq"];
const cardLabels: Record<string, string> = { "": "無", yellow: "黃牌", red: "紅牌", dq: "DQ" };

/** Bypass can change from loading a match until it ends, as the server allows. */
const bypassStates: FieldState[] = ["pre_start", "running"];

/**
 * The head referee's tablet, after Cheesy Arena's referee panel: cards, bypass and
 * the field stop on the left, the score and fouls on the right, and the field
 * signals and confirming the score along the bottom, away from the stop.
 */
export function HeadRefereePage() {
  const { snapshot, match } = useField();
  const queue = usePanelQueue();
  const field = useAction();
  const postedKey = usePostedResult(match);
  const send = (body: Record<string, unknown>) => queue.enqueue(() => apiSend("POST", "/api/v1/match/score", body));
  const sides = useAllianceSides();
  const alliances = sides.sides;
  const editable = !!match && canEditScore(match, snapshot);
  // Conduct before the match can still earn a card.
  const cardsOpen = !!match && canGiveCard(match);
  const screens = seasonScreens(match?.score.seasonId);
  const running = snapshot?.state === "running";
  // A red card or DQ loses a playoff match for the alliance, and costs a qualification team its ranking points.
  const playoff = match?.match?.type === "playoff";
  const fieldIO = snapshot?.fieldIO;
  // The field lights only mean something once a match is on the field.
  const loaded = Boolean(snapshot && snapshot.state !== "idle");

  return (
    <div className="panel-tablet neutral">
      <PanelBanner title="主裁判" snapshot={snapshot} match={match} sides={sides} />
      <QueueStatus queue={queue} />
      <ErrorText>{field.error}</ErrorText>
      <div className="panel-body head-body">
        <div className="head-left">
          <h3>紅黃牌（點一下切換：無 → 黃 → 紅 → DQ）</h3>
          <div className="card-tiles">
            {alliances.map((alliance, sideIndex) => (
              <div key={alliance} className="tile-column">
                {stationOrder(teamsOf(match, alliance), sideIndex).map((team, index) => {
                  const card = match?.score.cards[String(team)] ?? "";
                  const next = cardCycle[(cardCycle.indexOf(card) + 1) % cardCycle.length];
                  // A yellow from an earlier match shows where this match's card would.
                  const carried = team !== 0 && (match?.score.carried ?? []).includes(team);
                  const shown = card || (carried ? "yellow" : "");
                  const label = card ? (cardLabels[card] ?? card) : carried ? "黃牌" : cardLabels[""];
                  const nextLabel = next === "yellow" && carried ? cardLabels.red : next === "" && carried ? cardLabels.yellow : cardLabels[next];
                  const consequence = card === "red" || card === "dq" ? (playoff ? "・判負" : "・0 RP") : "";
                  return (
                    <button
                      key={index}
                      type="button"
                      className={`card-tile ${alliance}${shown ? ` card-${shown}` : ""}`}
                      disabled={!cardsOpen || team === 0}
                      aria-label={`${team}：${label}，按一下改為${nextLabel}`}
                      onClick={() => send({ command: "set_card", team, card: next })}
                    >
                      {team || "—"}
                      <small>
                        {label}
                        {consequence}
                      </small>
                    </button>
                  );
                })}
              </div>
            ))}
          </div>
          <h3>Bypass</h3>
          <div className="bypass-tiles">
            {snapshot &&
              alliances.map((alliance, sideIndex) => (
                <div key={alliance} className="tile-column">
                  {stationOrder(
                    snapshot.stations.filter((station) => station.station.startsWith(alliance === "red" ? "R" : "B")),
                    sideIndex,
                  ).map((station) => (
                    <button
                      key={station.station}
                      type="button"
                      className={`bypass-tile ${alliance}${station.bypass ? " on" : ""}${
                        !snapshot.noDriverStations && connectedButBypassed(station) ? " arrived" : ""
                      }${stopPathLost(snapshot, station) ? " halted" : ""}`}
                      aria-pressed={station.bypass}
                      disabled={field.busy || !bypassStates.includes(snapshot.state) || station.team === 0}
                      onClick={async () => {
                        if (station.bypass && running && !await askConfirm(`恢復啟用 ${station.station}？`)) return;
                        void field.run(() =>
                          fieldCommand({ command: "set_bypass", station: station.station, bypass: !station.bypass }),
                        );
                      }}
                    >
                      {station.station} {station.team || ""}
                      <small>
                        {station.bypass
                          ? !snapshot.noDriverStations && connectedButBypassed(station)
                            ? "已連線但仍 Bypass"
                            : "已 Bypass"
                          : "正常"}
                        {station.eStop && "・E-stop"}
                        {station.aStop && "・A-stop"}
                        {stopPathLost(snapshot, station) && `・停用（${stopPathLost(snapshot, station)}）`}
                      </small>
                    </button>
                  ))}
                </div>
              ))}
          </div>
          <h3>送出狀態</h3>
          <div className="submit-status">
            {alliances.map((alliance) => {
              const count = match?.score.panels?.[alliance] ?? { connected: 0, submitted: 0 };
              const done = count.submitted >= count.connected;
              return (
                <div key={alliance} className={done ? "done" : "waiting"}>
                  {allianceLabels[alliance]}記分 {count.connected === 0 ? "無平板" : `${count.submitted} / ${count.connected}`}
                </div>
              );
            })}
          </div>
          {snapshot?.fieldEStop && (
            <p role="alert" className="panel-warning">
              場地已急停
            </p>
          )}
          {/* Emergency stops act on the first press, like the physical buttons. */}
          <button
            type="button"
            className="panel-estop"
            disabled={!running}
            onClick={() => void field.run(() => fieldCommand({ command: "field_estop" }))}
          >
            場地急停
          </button>
        </div>
        <div className="head-right">
          {match?.score.open ? (
            <>
              {/* The score and the foul buttons stay in view however long the foul list grows. */}
              <div className="head-sticky">
                <div className="referee-summaries">
                  {alliances.map((alliance) =>
                    screens?.RefereeSummary ? (
                      <screens.RefereeSummary
                        key={alliance}
                        alliance={alliance}
                        score={match.score}
                        teams={teamsOf(match, alliance)}
                      />
                    ) : (
                      <div key={alliance} className={`referee-summary ${alliance}`}>
                        {allianceLabels[alliance]} {match.score[alliance].score} 分・{screens?.summary(match.score[alliance])}
                      </div>
                    ),
                  )}
                </div>
                {match.outcome?.reason && (
                  <p className="panel-warning" role="status">
                    {tiebreakText(match.outcome.winner, match.outcome.reason, true)}
                  </p>
                )}
                <h3>犯規</h3>
                <BeforeStartHint match={match} snapshot={snapshot} />
                <FoulButtons sides={alliances} send={send} disabled={!editable} />
              </div>
              <FoulList match={match} send={send} editable={editable} />
            </>
          ) : (
            <p className="panel-waiting">尚未開放計分，請等待載入比賽。</p>
          )}
        </div>
      </div>
      <div className="head-controls">
        <span className="head-note">
          {postedKey
            ? `成績已公布：${postedKey}`
            : match?.score.confirmed
              ? `已確認（${match.score.confirmedBy}），分數已鎖定；要修改請先取消確認`
              : running
                ? "比賽中不能確認"
                : ""}
        </span>
        <button
          type="button"
          className="signal-count"
          aria-pressed={fieldIO?.fieldVolunteers ?? false}
          disabled={field.busy || !loaded || running}
          onClick={() =>
            void field.run(() => fieldCommand({ command: "field_volunteers", on: !fieldIO?.fieldVolunteers }))
          }
        >
          計分中燈號
          <small>{fieldIO?.fieldVolunteers ? "亮・按一下關" : "滅・按一下開"}</small>
        </button>
        <button
          type="button"
          className="signal-reset"
          aria-pressed={fieldIO?.fieldReset ?? false}
          disabled={field.busy || !loaded || running}
          onClick={() => void field.run(() => fieldCommand({ command: "field_reset", on: !fieldIO?.fieldReset }))}
        >
          可重置燈號
          <small>{fieldIO?.fieldReset ? "亮・按一下關" : "滅・按一下開"}</small>
        </button>
        {match?.stage === "review" && match.score.confirmed ? (
          <button
            type="button"
            className="secondary"
            onClick={() => queue.enqueue(() => apiSend("POST", "/api/v1/match/unconfirm"))}
          >
            取消確認
          </button>
        ) : (
          <button
            type="button"
            className="panel-commit"
            disabled={match?.stage !== "review"}
            onClick={() => queue.enqueue(() => apiSend("POST", "/api/v1/match/confirm"))}
          >
            確認
          </button>
        )}
      </div>
    </div>
  );
}

/** Returns a match's key once its result is public. Only a public result proves posting: discarding also ends the stage. */
function usePostedResult(match: MatchState | undefined): string {
  const committedKey = useRef("");
  const [postedKey, setPostedKey] = useState("");
  const stage = match?.stage;
  const matchKey = match?.score.matchKey;

  useEffect(() => {
    let current = true;
    if (stage === "committed") {
      committedKey.current = matchKey ?? "";
    }
    if (stage === "none" && committedKey.current) {
      const key = committedKey.current;
      committedKey.current = "";
      apiGet(`/api/v1/matches/${encodeURIComponent(key)}/result`)
        .then(() => {
          if (current) {
            setPostedKey(key);
          }
        })
        .catch(() => undefined);
    }
    if (stage && stage !== "none") {
      setPostedKey("");
    }
    return () => {
      current = false;
    };
  }, [stage, matchKey]);

  return postedKey;
}
