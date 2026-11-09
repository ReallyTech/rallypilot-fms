import { useCallback, useEffect, useState, type FormEvent } from "react";
import { apiGet, apiSend } from "../../api";
import { Card, ErrorText, can, useAction } from "../../ui";
import type { PageProps } from "../../routes";
import { BreakControl } from "./BreakControl";
import "./alliance.css";

interface SelectionView {
  active: boolean;
  complete: boolean;
  teamsPerAlliance: number;
  alliances: { seed: number; picks: number[] }[];
  currentSeed: number;
  round: number;
  available: { team: number; rank: number; declined: boolean }[];
  timerEndsAtMs: number;
  canUndo: boolean;
}

interface OfficialAlliance {
  seed: number;
  picks: number[];
  backups: number[] | null;
}

const refreshPeriodMs = 1000;
const secondsPerMillisecond = 1000;

function useCountdown(endsAtMs: number): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!endsAtMs) {
      return undefined;
    }
    const timer = window.setInterval(() => setNow(Date.now()), refreshPeriodMs / 4);
    return () => window.clearInterval(timer);
  }, [endsAtMs]);
  return endsAtMs ? Math.max(Math.ceil((endsAtMs - now) / secondsPerMillisecond), 0) : 0;
}

export function SelectionPage({ user }: PageProps) {
  const [view, setView] = useState<SelectionView | null>(null);
  const { error, busy, run } = useAction();
  const canRun = can(user, "scorekeeper");
  const remaining = useCountdown(view?.timerEndsAtMs ?? 0);

  const refresh = useCallback(() => {
    apiGet<SelectionView>("/api/v1/alliance-selection").then(setView).catch(() => undefined);
  }, []);

  // Another operator may also be working the selection.
  useEffect(() => {
    refresh();
    const timer = window.setInterval(refresh, refreshPeriodMs);
    return () => window.clearInterval(timer);
  }, [refresh]);

  const act = (action: string, team?: number) =>
    run(async () => setView(await apiSend<SelectionView>("POST", "/api/v1/alliance-selection/action", { action, team })));

  return (
    <>
      {!view?.active ? (
        <StartForm canRun={canRun} onStarted={setView} />
      ) : (
        <Card title={view.complete ? "聯盟選擇完成" : `第 ${view.round} 輪，聯盟 ${view.currentSeed} 選人`}>
          {!view.complete && (
            <div className="selection-clock">
              <span className="selection-time" aria-live="off">
                {view.timerEndsAtMs ? `${remaining} 秒` : "計時未開始"}
              </span>
              <button className="secondary" disabled={busy} onClick={() => act("start_timer")}>開始計時</button>
              <button className="secondary" disabled={busy || !view.timerEndsAtMs} onClick={() => act("stop_timer")}>停止計時</button>
              <button className="secondary" disabled={busy} onClick={() => act("skip")}>時間到，跳過</button>
            </div>
          )}
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>聯盟</th>
                  <th>隊長</th>
                  {view.teamsPerAlliance > 1 && <th>第一選</th>}
                  {view.teamsPerAlliance > 2 && <th>第二選</th>}
                </tr>
              </thead>
              <tbody>
                {view.alliances.map((alliance) => (
                  <tr key={alliance.seed} className={alliance.seed === view.currentSeed ? "selection-current" : undefined}>
                    <td>{alliance.seed}</td>
                    {Array.from({ length: view.teamsPerAlliance }, (_, slot) => (
                      <td key={slot}>{alliance.picks[slot] ?? "—"}</td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {!view.complete && canRun && (
            <>
              <h3>可選隊伍</h3>
              <ul className="selection-teams">
                {view.available.map((candidate) => (
                  <li key={candidate.team} className={candidate.declined ? "selection-declined" : undefined}>
                    <span>#{candidate.rank}</span>
                    <strong>{candidate.team}</strong>
                    {candidate.declined ? <span className="badge warn">已拒絕</span> : (
                      <>
                        <button disabled={busy} onClick={() => act("accept", candidate.team)}>接受</button>
                        <button className="secondary" disabled={busy} onClick={() => act("decline", candidate.team)}>拒絕</button>
                      </>
                    )}
                    <button className="secondary small" disabled={busy} title="隊伍未到場"
                      onClick={() => {
                        if (window.confirm(`確定隊伍 ${candidate.team} 未到場，要移出名單？`)) {
                          void act("withdraw", candidate.team);
                        }
                      }}>未到場</button>
                  </li>
                ))}
              </ul>
            </>
          )}
          {canRun && (
            <div className="actions">
              <button className="secondary" disabled={busy || !view.canUndo} onClick={() => act("undo")}>復原上一步</button>
              {view.complete && (
                <button disabled={busy} onClick={() => run(async () => {
                  await apiSend("POST", "/api/v1/alliance-selection/finish");
                  refresh();
                })}>儲存聯盟</button>
              )}
              <button className="secondary" disabled={busy} onClick={() => {
                if (window.confirm("確定要取消這次聯盟選擇？目前的選擇會全部消失。")) {
                  void run(async () => {
                    await apiSend("DELETE", "/api/v1/alliance-selection");
                    refresh();
                  });
                }
              }}>取消選擇</button>
            </div>
          )}
          <ErrorText>{error}</ErrorText>
        </Card>
      )}
      {!view?.active && <OfficialAlliances canEdit={can(user, "scorekeeper", "head_ref")} />}
      <BreakControl canRun={can(user, "scorekeeper", "fta")} />
    </>
  );
}

function StartForm({ canRun, onStarted }: { canRun: boolean; onStarted: (view: SelectionView) => void }) {
  const [numAlliances, setNumAlliances] = useState("8");
  const { error, busy, run } = useAction();

  function submit(event: FormEvent) {
    event.preventDefault();
    void run(async () => {
      onStarted(await apiSend<SelectionView>("POST", "/api/v1/alliance-selection/start", {
        numAlliances: Number(numAlliances),
      }));
    });
  }

  return (
    <Card title="聯盟選擇">
      <p className="muted">依目前資格賽排名開始。隊長由排名決定，每一步都會保存，可以復原。</p>
      {canRun && (
        <form className="load-form" onSubmit={submit}>
          <label>
            聯盟數
            <input type="number" min="2" max="16" value={numAlliances} onChange={(e) => setNumAlliances(e.target.value)} />
          </label>
          <button disabled={busy}>開始選擇</button>
        </form>
      )}
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}

/** Saved alliances. A backup team that has not played can still be taken back. */
function OfficialAlliances({ canEdit }: { canEdit: boolean }) {
  const [alliances, setAlliances] = useState<OfficialAlliance[]>([]);
  const { error, busy, run } = useAction();

  const refresh = useCallback(() => {
    apiGet<{ alliances: OfficialAlliance[] }>("/api/v1/alliances").then((data) => setAlliances(data.alliances)).catch(() => undefined);
  }, []);
  useEffect(refresh, [refresh]);

  if (alliances.length === 0) {
    return null;
  }
  return (
    <Card title="目前聯盟">
      <div className="table-wrap">
        <table>
          <thead><tr><th>聯盟</th><th>成員</th><th>替補</th></tr></thead>
          <tbody>
            {alliances.map((alliance) => (
              <tr key={alliance.seed}>
                <td>{alliance.seed}</td>
                <td>{alliance.picks.join("、")}</td>
                <td>
                  {(alliance.backups ?? []).map((team) => (
                    <span key={team} className="selection-backup">
                      {team}
                      {canEdit && (
                        <button className="secondary small" disabled={busy}
                          onClick={() => {
                            if (window.confirm(`確定要移除聯盟 ${alliance.seed} 的替補 ${team}？`)) {
                              void run(async () => {
                                await apiSend("DELETE", `/api/v1/alliances/${alliance.seed}/backups/${team}`);
                                refresh();
                              });
                            }
                          }}>移除</button>
                      )}
                    </span>
                  ))}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}
