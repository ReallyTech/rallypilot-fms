import { useCallback, useEffect, useState, type FormEvent } from "react";
import { ApiError, apiGet, apiSend, fieldCommand, type User } from "../../api";
import {
  useField,
  type AudienceMode,
  type Condition,
  type FieldSnapshot,
  type FieldState,
} from "../../field";
import { useQueryParam } from "../../router";
import { Card, ErrorText, can, stationNames, useAction } from "../../ui";
import { PublishStatusBadge } from "../publishing/PublishStatusBadge";
import { BreakControl } from "../alliance/BreakControl";
import { Lineup, OptionsTab, StationTable } from "./MatchExtras";
import { ResultActions, ScorePanel } from "./ScorePanel";

const stateLabels: Record<FieldState, string> = {
  idle: "未載入比賽",
  pre_start: "等待 Prestart",
  prestarting: "Prestart 進行中",
  prestarted: "Prestart 完成",
  running: "比賽中",
  post_match: "比賽結束",
};

const tabs = [
  { id: "schedule", label: "賽程" },
  { id: "score", label: "分數" },
  { id: "status", label: "狀態" },
  { id: "options", label: "選項" },
  { id: "screens", label: "畫面" },
];

interface Match {
  key: string;
  type: string;
  label: string;
  teams: number[];
  hidden?: boolean;
  winner?: string;
  redSeed?: number;
  blueSeed?: number;
  number?: number;
}

export function MatchPlayPage({ user }: { user: User | null }) {
  const { snapshot, match, connected } = useField();
  const [tab, setTab] = useQueryParam("tab", "schedule");
  const canRun = can(user, "fta", "scorekeeper");
  const canStop = canRun || can(user, "head_ref");

  if (!snapshot) {
    return <Card>{connected ? "等待場地資料" : "連線到場地中"}</Card>;
  }
  return (
    <>
      <Status snapshot={snapshot} connected={connected} showPublishing={can(user, "scorekeeper")} />
      <div className="match-scores">
        <span className="red-text">紅 {match?.score.red.score ?? 0}</span>
        <span className="blue-text">藍 {match?.score.blue.score ?? 0}</span>
      </div>
      <StationTable snapshot={snapshot} />
      <Lineup canRun={canRun} />
      {canStop && <Controls snapshot={snapshot} canRun={canRun} stage={match?.stage ?? "none"} />}
      {match && <ResultActions user={user} state={match} />}
      <nav className="tabs" aria-label="比賽控制分頁">
        {tabs.map(({ id, label }) => (
          <button
            key={id}
            className={tab === id ? "tab current" : "tab"}
            aria-current={tab === id ? "page" : undefined}
            onClick={() => setTab(id)}
          >
            {label}
          </button>
        ))}
      </nav>
      {tab === "schedule" && <MatchList user={user} stage={match?.stage ?? "none"} />}
      {tab === "score" &&
        (match?.match ? <ScorePanel user={user} state={match} /> : <Card>尚未載入比賽</Card>)}
      {tab === "status" && <StationTable snapshot={snapshot} />}
      {tab === "options" && (
        <>
          <OptionsTab />
          <BreakControl canRun={canRun} />
        </>
      )}
      {tab === "screens" && <ScreensTab canRun={canRun} />}
    </>
  );
}

// prestartBlockingConditions are the start conditions that also refuse Prestart,
// so they are worth showing before the operator presses it.
const prestartBlockingConditions = ["plc", "buttons"];

// stackLightLabels names the field stack light outputs shown on the control page.
const stackLightLabels: Record<string, string> = {
  red: "紅燈",
  blue: "藍燈",
  orange: "橘燈",
  green: "綠燈",
  buzzer: "蜂鳴器",
};

function Status({
  snapshot,
  connected,
  showPublishing,
}: {
  snapshot: FieldSnapshot;
  connected: boolean;
  showPublishing: boolean;
}) {
  return (
    <section className="card status" aria-live="polite">
      <div>
        <strong>{stateLabels[snapshot.state]}</strong>
        {snapshot.aborted && <span className="badge danger">已中止</span>}
        {snapshot.phase && <span className="badge">{snapshot.phase}</span>}
        {snapshot.noDriverStations && <span className="badge">不使用 Driver Station</span>}
        {!connected && <span className="badge danger">與伺服器斷線，資料可能過時</span>}
      </div>
      <div className="clock">{snapshot.secondsRemaining}</div>
      <div className="muted">
        {snapshot.matchType ? `${snapshot.matchType} #${snapshot.matchNumber}` : "尚未載入比賽"}
      </div>
      {!snapshot.dsService.ready && !snapshot.noDriverStations && (
        <p className="error">Driver Station 服務未就緒：{snapshot.dsService.error}</p>
      )}
      {snapshot.dsService.warning && !snapshot.noDriverStations && (
        <p className="warning">{snapshot.dsService.warning}</p>
      )}
      {snapshot.networkError && <p className="error">網路設定失敗：{snapshot.networkError}</p>}
      {snapshot.fieldEStop && <p className="error">場地急停已按下</p>}
      {snapshot.fieldIO?.plcEnabled && <p>PLC：{snapshot.fieldIO.plcHealthy ? "正常" : "異常"}</p>}
      {snapshot.fieldIO && (
        <div aria-label="場地燈號">
          {Object.entries(snapshot.fieldIO.stack).map(([color, on]) => (
            <span key={color} className="badge" style={{ opacity: on ? 1 : 0.35 }}>
              {stackLightLabels[color]}：{on ? "開" : "關"}
            </span>
          ))}
        </div>
      )}
      {showPublishing && <PublishStatusBadge />}
    </section>
  );
}

function Controls({ snapshot, canRun, stage }: { snapshot: FieldSnapshot; canRun: boolean; stage: string }) {
  const [problem, setProblem] = useState<{ message: string; conditions: Condition[] } | null>(null);
  const [busy, setBusy] = useState(false);
  const state = snapshot.state;

  async function send(body: Record<string, unknown>) {
    setBusy(true);
    setProblem(null);
    try {
      await fieldCommand(body);
    } catch (failure) {
      setProblem({
        message: failure instanceof Error ? failure.message : "指令失敗",
        conditions: failure instanceof ApiError ? failure.conditions : [],
      });
    } finally {
      setBusy(false);
    }
  }

  const showScreen = (audience: string) =>
    apiSend("PUT", "/api/v1/presentation", { audience }).catch((failure) =>
      setProblem({ message: String(failure), conditions: [] }),
    );
  const preMatch = state === "pre_start" || state === "prestarting" || state === "prestarted";
  return (
    <Card title="場地控制">
      <button
        className={snapshot.fieldIO?.fieldReset ? "field-reset-on" : "secondary"}
        disabled={busy}
        aria-pressed={snapshot.fieldIO?.fieldReset ?? false}
        onClick={() => send({ command: "field_reset", on: !snapshot.fieldIO?.fieldReset })}
      >
        場地重置：{snapshot.fieldIO?.fieldReset ? "開" : "關"}
      </button>
      {canRun && preMatch && (
        <div className="actions">
          <button onClick={() => showScreen("preview")}>顯示比賽預覽</button>
          <button onClick={() => showScreen("match")}>顯示分數</button>
        </div>
      )}
      {canRun && stage === "none" && (state === "idle" || state === "pre_start") && (
        <LoadTestForm busy={busy} onLoad={(match) => send({ command: "load_match", match })} />
      )}
      <div className="actions">
        {canRun && state === "pre_start" && (
          <button disabled={busy} onClick={() => send({ command: "prestart" })}>
            Prestart
          </button>
        )}
        {canRun && (state === "prestarting" || state === "prestarted") && (
          <button
            className="secondary"
            disabled={busy}
            onClick={() => {
              if (window.confirm("確定要退回 Prestart 之前？")) {
                void send({ command: "cancel_prestart" });
              }
            }}
          >
            取消 Prestart
          </button>
        )}
        {canRun && state === "prestarted" && (
          <>
            <button className="secondary" disabled={busy} onClick={() => send({ command: "reset_network" })}>
              重設網路
            </button>
            <button disabled={busy || !snapshot.canStart} onClick={() => send({ command: "start" })}>
              開始比賽
            </button>
          </>
        )}
        {state === "running" && (
          <>
            <button
              className="secondary"
              disabled={busy}
              onClick={() => {
                if (window.confirm("確定要中止比賽？")) {
                  void send({ command: "abort" });
                }
              }}
            >
              中止比賽
            </button>
            {/* Emergency stops act on the first press, like the physical buttons. */}
            <button className="danger" onClick={() => send({ command: "field_estop" })}>
              場地急停
            </button>
          </>
        )}
        {canRun && state === "post_match" && stage !== "review" && stage !== "committed" && (
          <button disabled={busy} onClick={() => send({ command: "reset" })}>
            重設場地
          </button>
        )}
      </div>

      {canRun && preMatch && (
        <div className="actions">
          <button
            className="secondary small"
            disabled={busy}
            onClick={() => send({ command: "set_bypass_all" })}
          >
            全部 Bypass
          </button>
          {snapshot.stations
            .filter((station) => station.team !== 0)
            .map((station) => (
              <label key={station.station} className="check">
                <input
                  type="checkbox"
                  checked={station.bypass}
                  disabled={busy || station.team === 0}
                  onChange={(event) =>
                    send({ command: "set_bypass", station: station.station, bypass: event.target.checked })
                  }
                />
                Bypass {station.station}
              </label>
            ))}
        </div>
      )}
      {state === "running" && (
        <div className="actions">
          {snapshot.stations
            .filter((station) => station.team !== 0)
            .map((station) => (
              <button
                key={station.station}
                disabled={busy}
                aria-pressed={station.bypass}
                onClick={() => {
                  if (!station.bypass || window.confirm(`恢復啟用 ${station.station}？`))
                    void send({ command: "set_bypass", station: station.station, bypass: !station.bypass });
                }}
              >
                Bypass {station.station}：{station.bypass ? "開" : "關"}
              </button>
            ))}
        </div>
      )}
      {state === "running" && (
        <div className="actions">
          {snapshot.stations
            .filter((station) => station.team !== 0)
            .map((station) => (
              <button
                key={station.station}
                className="danger"
                disabled={busy || station.team === 0 || station.eStop}
                onClick={() => {
                  if (window.confirm(`確定急停 ${station.station}？`))
                    void send({ command: "estop", station: station.station });
                }}
              >
                E-stop {station.station}
              </button>
            ))}
        </div>
      )}

      {state === "pre_start" && (
        <ConditionList
          conditions={snapshot.startConditions.filter((condition) =>
            prestartBlockingConditions.includes(condition.code),
          )}
        />
      )}
      {state === "prestarted" && !snapshot.canStart && (
        <ConditionList conditions={snapshot.startConditions} />
      )}
      {problem && (
        <div role="alert">
          <p className="error">{problem.message}</p>
          <ConditionList conditions={problem.conditions} />
        </div>
      )}
    </Card>
  );
}

function ConditionList({ conditions }: { conditions: Condition[] }) {
  if (conditions.length === 0) {
    return null;
  }
  return (
    <ul className="conditions">
      {conditions.map((condition) => (
        <li key={`${condition.code}-${condition.station ?? ""}`}>{condition.message}</li>
      ))}
    </ul>
  );
}

function LoadTestForm({
  busy,
  onLoad,
}: {
  busy: boolean;
  onLoad: (match: { type: string; number: number; teams: number[] }) => void;
}) {
  const [number, setNumber] = useState("0");
  const [teams, setTeams] = useState<string[]>(["", "", "", "", "", ""]);

  function submit(event: FormEvent) {
    event.preventDefault();
    onLoad({ type: "test", number: Number(number) || 0, teams: teams.map((team) => Number(team) || 0) });
  }

  return (
    <form className="load-form" onSubmit={submit}>
      <label>
        測試賽編號
        <input type="number" min="0" value={number} onChange={(event) => setNumber(event.target.value)} />
      </label>
      {stationNames.map((station, index) => (
        <label key={station}>
          {station}
          <input
            inputMode="numeric"
            value={teams[index]}
            onChange={(event) => setTeams(teams.map((team, i) => (i === index ? event.target.value : team)))}
          />
        </label>
      ))}
      <button className="secondary" disabled={busy}>
        載入測試賽
      </button>
    </form>
  );
}

function MatchList({ user, stage }: { user: User | null; stage: string }) {
  const [matches, setMatches] = useState<Match[]>([]);
  const { error, busy, run } = useAction();
  const canLoad = can(user, "scorekeeper", "fta") && stage === "none";

  const refresh = useCallback(() => {
    apiGet<{ matches: Match[] }>("/api/v1/matches")
      .then((data) => setMatches(data.matches))
      .catch(() => undefined);
  }, []);
  useEffect(refresh, [refresh, stage]);

  const loadedKey = useField().match?.match?.key;
  const activeType = matches.find((entry) => entry.key === loadedKey)?.type;
  const visible = matches
    .filter((match) => !match.hidden && (!activeType || match.type === activeType))
    .sort((first, second) => (first.number ?? 0) - (second.number ?? 0));
  const nextKey = visible.find((entry) => !entry.winner && entry.key !== loadedKey)?.key;
  return (
    <Card title="賽程">
      {visible.length === 0 ? (
        <p className="muted">尚無賽程</p>
      ) : (
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>比賽</th>
                {stationNames.map((station) => (
                  <th key={station}>{station}</th>
                ))}
                <th>結果</th>
                <th aria-label="操作" />
              </tr>
            </thead>
            <tbody>
              {visible.map((match) => {
                const undecided = match.type === "playoff" && (!match.redSeed || !match.blueSeed);
                return (
                  <tr key={match.key} className={match.key === nextKey ? "next-match" : undefined}>
                    <td>
                      {match.label} {match.key === loadedKey ? "已載入" : match.winner ? "已賽" : ""}
                    </td>
                    {match.teams.map((team, i) => (
                      <td key={i} className={i < 3 ? "red-text" : "blue-text"}>
                        {team || "—"}
                      </td>
                    ))}
                    <td>
                      {match.winner === "tie"
                        ? "平手"
                        : match.winner === "red"
                          ? "紅方"
                          : match.winner === "blue"
                            ? "藍方"
                            : ""}
                    </td>
                    <td>
                      {canLoad && !undecided && (
                        <button
                          className="secondary small"
                          disabled={busy}
                          onClick={() => {
                            const replay = Boolean(match.winner);
                            if (!replay || window.confirm(`確定要重賽 ${match.label}？`)) {
                              void run(() =>
                                apiSend("POST", "/api/v1/match/load", { key: match.key, replay }),
                              );
                            }
                          }}
                        >
                          {match.winner ? "重賽" : "載入"}
                        </button>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}

const audienceModes: { mode: AudienceMode; label: string }[] = [
  { mode: "blank", label: "空白" },
  { mode: "logo", label: "Logo" },
  { mode: "preview", label: "賽前預覽" },
  { mode: "match", label: "比賽分數" },
  { mode: "bracket", label: "賽圖" },
  { mode: "rankings", label: "排名" },
  { mode: "alliance_selection", label: "聯盟選擇" },
  { mode: "break", label: "休息倒數" },
  { mode: "message", label: "訊息" },
  { mode: "awards", label: "獎項" },
];

function ScreensTab({ canRun }: { canRun: boolean }) {
  const { presentation } = useField();
  const { error, busy, run } = useAction();
  const [title, setTitle] = useState("");
  const [subtitle, setSubtitle] = useState("");
  const send = (body: Record<string, unknown>) => run(() => apiSend("PUT", "/api/v1/presentation", body));

  return (
    <Card title="觀眾畫面">
      <p className="muted">目前：{presentation?.audience ?? "—"}。賽果畫面只能由「公布成績」觸發。</p>
      {canRun && (
        <>
          <div className="actions">
            {audienceModes.map(({ mode, label }) => (
              <button
                key={mode}
                className={presentation?.audience === mode ? "" : "secondary"}
                disabled={busy}
                onClick={() => send({ audience: mode })}
              >
                {label}
              </button>
            ))}
          </div>
          <form
            className="load-form"
            onSubmit={(event) => {
              event.preventDefault();
              void send({ message: { title, subtitle }, audience: "message" });
            }}
          >
            <label>
              訊息標題
              <input value={title} onChange={(e) => setTitle(e.target.value)} />
            </label>
            <label>
              訊息副標題
              <input value={subtitle} onChange={(e) => setSubtitle(e.target.value)} />
            </label>
            <button className="secondary" disabled={busy}>
              顯示訊息
            </button>
            <button
              type="button"
              disabled={busy}
              onClick={() => send({ lowerThird: { visible: true, title, subtitle } })}
            >
              顯示下方字幕
            </button>
            <button
              type="button"
              disabled={busy}
              onClick={() => send({ lowerThird: { visible: false, title, subtitle } })}
            >
              隱藏下方字幕
            </button>
          </form>
        </>
      )}
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}
