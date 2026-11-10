import { AlliancePenalties, RuleCallList } from "./Penalties";
import { useEffect, useRef, useState } from "react";
import { apiGet, apiSend, fieldCommand } from "../../api";
import { useField, type AllianceName, type MatchState } from "../../field";
import { Card, ErrorText, useAction } from "../../ui";
import { ConfirmationStatus, ConnectionWarning, QueueStatus, stageLabels } from "./common";
import { usePanelQueue } from "./queue";
import "./tablet.css";

type SendScore = (body: Record<string, unknown>) => void;

const alliances: AllianceName[] = ["red", "blue"];

/** The head referee's tablet: fouls, cards, the field stop and confirming the score. */
export function HeadRefereePage() {
  const { snapshot, match, connected } = useField();
  const queue = usePanelQueue();
  const emergency = useAction();
  const postedKey = usePostedResult(match);
  const send: SendScore = (body) => queue.enqueue(() => apiSend("POST", "/api/v1/match/score", body));

  return (
    <div className="referee-tablet">
      <ConnectionWarning connected={connected} />
      <Card title="場地安全">
        {/* Emergency stops act on the first press, like the physical buttons. */}
        <button
          className="tablet-estop"
          disabled={snapshot?.state !== "running"}
          onClick={() => void emergency.run(() => fieldCommand({ command: "field_estop" }))}
        >
          場地急停
        </button>
        <button
          className={snapshot?.fieldIO?.fieldReset ? "field-reset-on" : "secondary"}
          disabled={emergency.busy || !snapshot}
          aria-pressed={snapshot?.fieldIO?.fieldReset ?? false}
          onClick={() =>
            void emergency.run(() =>
              fieldCommand({ command: "field_reset", on: !snapshot?.fieldIO?.fieldReset }),
            )
          }
        >
          場地重置：{snapshot?.fieldIO?.fieldReset ? "開" : "關"}
        </button>
        <ErrorText>{emergency.error}</ErrorText>
        {snapshot?.fieldEStop && <p role="alert">場地已急停</p>}
        <div className="tablet-grid">
          {snapshot?.stations
            .filter((station) => station.team !== 0)
            .map((station) => (
              <p key={station.station}>
                {station.station}・{station.team}：{station.bypass ? "Bypass" : "未 Bypass"}
                {station.eStop && "・E-stop"}
                {station.aStop && "・A-stop"}
                {station.refereeEStop && "・裁判急停"}
                {snapshot.state === "running" && (
                  <>
                    <button
                      disabled={emergency.busy}
                      aria-pressed={station.bypass}
                      onClick={() => {
                        if (!station.bypass || window.confirm(`恢復啟用 ${station.station}？`))
                          void emergency.run(() =>
                            fieldCommand({
                              command: "set_bypass",
                              station: station.station,
                              bypass: !station.bypass,
                            }),
                          );
                      }}
                    >
                      Bypass {station.station}：{station.bypass ? "開" : "關"}
                    </button>
                    <button
                      disabled={emergency.busy || station.eStop}
                      onClick={() => {
                        if (window.confirm(`確定急停 ${station.station}？`))
                          void emergency.run(() =>
                            fieldCommand({ command: "estop", station: station.station }),
                          );
                      }}
                    >
                      E-stop {station.station}
                    </button>
                  </>
                )}
              </p>
            ))}
        </div>
      </Card>
      <QueueStatus queue={queue} />
      {postedKey && (
        <p role="status" className="tablet-confirmed">
          成績已公布：{postedKey}
        </p>
      )}
      {!match?.match ? (
        <Card title="等待比賽">
          <p>尚未載入比賽。</p>
        </Card>
      ) : (
        <>
          <Card title={match.match.label}>
            <p>{stageLabels[match.stage]}</p>
            <div className="tablet-scoreline">
              紅方 {match.score.red.score} : {match.score.blue.score} 藍方
            </div>
            <ConfirmationStatus score={match.score} />
            <button
              disabled={match.stage !== "review" || match.score.confirmed}
              onClick={() => queue.enqueue(() => apiSend("POST", "/api/v1/match/confirm"))}
            >
              確認分數
            </button>
            {match.stage === "finished" && <p>測試賽不提交成績，也不需要確認。</p>}
          </Card>
          {match.score.open ? (
            <>
              <div className="tablet-grid">
                {alliances.map((alliance) => (
                  <AlliancePenalties key={alliance} alliance={alliance} match={match} send={send} />
                ))}
              </div>
              {match.score.ruleModule && <RuleCallList match={match} queue={queue} />}
            </>
          ) : (
            <p>等待開放下一場比賽計分。</p>
          )}
        </>
      )}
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
