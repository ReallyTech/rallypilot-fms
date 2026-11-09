import { useState, type FormEvent } from "react";
import { ApiError, fieldCommand, type User } from "./api";
import { useFieldStream, type Condition, type FieldSnapshot, type FieldState, type StationSnapshot } from "./field";

const stateLabels: Record<FieldState, string> = {
  idle: "未載入比賽",
  pre_start: "等待 Prestart",
  prestarting: "Prestart 進行中",
  prestarted: "Prestart 完成",
  running: "比賽中",
  post_match: "比賽結束",
};

const stationOrder = ["R1", "R2", "R3", "B1", "B2", "B3"];

export function FieldPanel({ user }: { user: User | null }) {
  const { snapshot, connected } = useFieldStream();
  const canRun = user !== null && ["admin", "fta", "scorekeeper"].includes(user.role);
  const canStop = canRun || user?.role === "head_ref";

  if (!snapshot) {
    return <section className="card">{connected ? "等待場地資料" : "連線到場地中"}</section>;
  }
  return (
    <>
      <Status snapshot={snapshot} connected={connected} />
      <div className="stations">
        {snapshot.stations.map((station) => (
          <StationCard key={station.station} station={station} />
        ))}
      </div>
      {canStop && <Controls snapshot={snapshot} canRun={canRun} />}
    </>
  );
}

function Status({ snapshot, connected }: { snapshot: FieldSnapshot; connected: boolean }) {
  return (
    <section className="card status" aria-live="polite">
      <div>
        <strong>{stateLabels[snapshot.state]}</strong>
        {snapshot.aborted && <span className="badge danger">已中止</span>}
        {snapshot.phase && <span className="badge">{snapshot.phase}</span>}
        {!connected && <span className="badge danger">與伺服器斷線，資料可能過時</span>}
      </div>
      <div className="clock">{snapshot.secondsRemaining}</div>
      <div className="muted">
        {snapshot.matchType ? `${snapshot.matchType} #${snapshot.matchNumber}` : "尚未載入比賽"}
      </div>
      {!snapshot.dsService.ready && (
        <p className="error">Driver Station 服務未就緒：{snapshot.dsService.error}</p>
      )}
      {snapshot.networkError && <p className="error">網路設定失敗：{snapshot.networkError}</p>}
      {snapshot.fieldEStop && <p className="error">場地急停已按下</p>}
    </section>
  );
}

function StationCard({ station }: { station: StationSnapshot }) {
  const { link } = station;
  const alliance = station.station.startsWith("R") ? "red" : "blue";
  return (
    <article className={`station ${alliance}`}>
      <header>
        <span>{station.station}</span>
        <strong>{station.team || "—"}</strong>
      </header>
      <dl>
        <Indicator label="DS" ok={link.ds} />
        <Indicator label="無線電" ok={link.radio} />
        <Indicator label="roboRIO" ok={link.rio} />
        <Indicator label="機器人" ok={link.robot} />
      </dl>
      <div className="muted">
        {link.robot ? `${link.batteryVolts.toFixed(1)} V · ${link.tripTimeMs} ms · 掉包 ${link.missedPackets}` : "無遙測"}
      </div>
      <div className="badges">
        {station.enabled && <span className="badge ok">已啟用</span>}
        {station.bypass && <span className="badge warn">Bypass</span>}
        {station.eStop && <span className="badge danger">E-stop</span>}
        {station.aStop && <span className="badge warn">A-stop</span>}
        {link.wrongStation && <span className="badge danger">接錯站位：{link.wrongStation}</span>}
      </div>
    </article>
  );
}

function Indicator({ label, ok }: { label: string; ok: boolean }) {
  return (
    <div className={ok ? "indicator ok" : "indicator bad"}>
      <dt>{label}</dt>
      <dd>{ok ? "連線" : "離線"}</dd>
    </div>
  );
}

function Controls({ snapshot, canRun }: { snapshot: FieldSnapshot; canRun: boolean }) {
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

  const preMatch = state === "pre_start" || state === "prestarting" || state === "prestarted";
  return (
    <section className="card">
      <h2>場地控制</h2>
      {canRun && (state === "idle" || state === "pre_start") && (
        <LoadMatchForm busy={busy} onLoad={(match) => send({ command: "load_match", match })} />
      )}
      <div className="actions">
        {canRun && state === "pre_start" && (
          <button disabled={busy} onClick={() => send({ command: "prestart" })}>Prestart</button>
        )}
        {canRun && (state === "prestarting" || state === "prestarted") && (
          <button
            className="secondary"
            disabled={busy}
            onClick={() => {
              if (state === "prestarting" || window.confirm("確定要退回 Prestart 之前？")) {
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
        {canRun && state === "post_match" && (
          <button disabled={busy} onClick={() => send({ command: "reset" })}>重設場地</button>
        )}
      </div>

      {canRun && preMatch && (
        <div className="actions">
          {snapshot.stations.map((station) => (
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
          {snapshot.stations.map((station) => (
            <button
              key={station.station}
              className="danger"
              disabled={station.team === 0 || station.eStop}
              onClick={() => send({ command: "estop", station: station.station })}
            >
              E-stop {station.station}
            </button>
          ))}
        </div>
      )}

      {state === "prestarted" && !snapshot.canStart && <ConditionList conditions={snapshot.startConditions} />}
      {problem && (
        <div role="alert">
          <p className="error">{problem.message}</p>
          <ConditionList conditions={problem.conditions} />
        </div>
      )}
    </section>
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

interface MatchForm {
  type: string;
  number: number;
  teams: number[];
}

function LoadMatchForm({ busy, onLoad }: { busy: boolean; onLoad: (match: MatchForm) => void }) {
  const [type, setType] = useState("test");
  const [number, setNumber] = useState("0");
  const [teams, setTeams] = useState<string[]>(["", "", "", "", "", ""]);

  function submit(event: FormEvent) {
    event.preventDefault();
    onLoad({ type, number: Number(number) || 0, teams: teams.map((team) => Number(team) || 0) });
  }

  return (
    <form className="load-form" onSubmit={submit}>
      <label>
        類型
        <select value={type} onChange={(event) => setType(event.target.value)}>
          <option value="test">測試</option>
          <option value="practice">練習</option>
          <option value="qualification">資格</option>
          <option value="playoff">季後</option>
        </select>
      </label>
      <label>
        場次
        <input type="number" min="0" value={number} onChange={(event) => setNumber(event.target.value)} />
      </label>
      {stationOrder.map((station, index) => (
        <label key={station}>
          {station}
          <input
            inputMode="numeric"
            value={teams[index]}
            onChange={(event) =>
              setTeams(teams.map((team, i) => (i === index ? event.target.value : team)))
            }
          />
        </label>
      ))}
      <button className="secondary" disabled={busy}>載入比賽</button>
    </form>
  );
}
