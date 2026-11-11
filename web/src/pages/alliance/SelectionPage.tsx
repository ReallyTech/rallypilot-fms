import { useCallback, useEffect, useState, type ReactNode } from "react";
import { apiGet, apiSend } from "../../api";
import { Link } from "../../router";
import { Card, ErrorText, can, useAction } from "../../ui";
import type { PageProps } from "../../routes";
import { BreakControl } from "./BreakControl";
import { PlayoffScheduleDialog } from "./PlayoffScheduleDialog";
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

interface EventSettings {
  numAlliances: number;
  playoffFormat: string;
  teamsPerAlliance: number;
}

const refreshPeriodMs = 1000;
const secondsPerMillisecond = 1000;

const formatNames: Record<string, string> = {
  double_elimination: "雙敗",
  single_elimination: "單敗",
};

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

/**
 * Alliance selection with the break countdown kept small on the left. The alliance
 * table is there from the start, empty until captains are called. Saving the
 * alliances asks when M1 starts and builds the bracket and its schedule.
 */
export function SelectionPage({ user }: PageProps) {
  const [view, setView] = useState<SelectionView | null>(null);
  const [settings, setSettings] = useState<EventSettings | null>(null);
  const [official, setOfficial] = useState<OfficialAlliance[]>([]);
  const [bracketBuilt, setBracketBuilt] = useState(false);
  const [dialogOpen, setDialogOpen] = useState(false);
  const canRun = can(user, "scorekeeper");

  const refresh = useCallback(() => {
    apiGet<SelectionView>("/api/v1/alliance-selection").then(setView).catch(() => undefined);
  }, []);
  const refreshOfficial = useCallback(() => {
    apiGet<{ alliances: OfficialAlliance[] }>("/api/v1/alliances")
      .then((data) => setOfficial(data.alliances))
      .catch(() => undefined);
    apiGet("/api/v1/playoffs")
      .then(() => setBracketBuilt(true))
      .catch(() => setBracketBuilt(false));
  }, []);

  // Another operator may also be working the selection.
  useEffect(() => {
    refresh();
    const timer = window.setInterval(refresh, refreshPeriodMs);
    return () => window.clearInterval(timer);
  }, [refresh]);
  useEffect(() => {
    apiGet<EventSettings>("/api/v1/event").then(setSettings).catch(() => undefined);
    refreshOfficial();
  }, [refreshOfficial]);

  const active = Boolean(view?.active);
  return (
    <div className="selection-layout">
      <aside className="selection-side">
        <BreakControl canRun={can(user, "scorekeeper", "fta")} compact />
      </aside>
      <div className="selection-main">
        {active && view ? (
          <LiveSelection
            view={view}
            canRun={canRun}
            onChange={setView}
            onSaved={() => {
              refresh();
              refreshOfficial();
              setDialogOpen(true);
            }}
            onCancelled={refresh}
          />
        ) : official.length > 0 ? (
          <SavedAlliances
            alliances={official}
            teamsPerAlliance={settings?.teamsPerAlliance ?? 3}
            canEdit={can(user, "scorekeeper", "head_ref")}
            canBuild={canRun}
            bracketBuilt={bracketBuilt}
            onChanged={refreshOfficial}
            onBuild={() => setDialogOpen(true)}
          />
        ) : (
          <NotStarted settings={settings} canRun={canRun} onStarted={setView} />
        )}
      </div>
      {dialogOpen && (
        <PlayoffScheduleDialog
          onClose={() => setDialogOpen(false)}
          onBuilt={() => {
            setDialogOpen(false);
            refreshOfficial();
          }}
        />
      )}
    </div>
  );
}

/** One table row per alliance; missing picks show as a dash. */
function AllianceTable({
  rows,
  teamsPerAlliance,
  currentSeed,
  extra,
}: {
  rows: { seed: number; picks: number[] }[];
  teamsPerAlliance: number;
  currentSeed?: number;
  extra?: (seed: number) => ReactNode;
}) {
  const pickHeadings = ["隊長", "第一選", "第二選", "第三選"].slice(0, teamsPerAlliance);
  return (
    <div className="table-wrap">
      <table className="alliance-table">
        <thead>
          <tr>
            <th>聯盟</th>
            {pickHeadings.map((heading) => (
              <th key={heading}>{heading}</th>
            ))}
            {extra && <th>替補</th>}
          </tr>
        </thead>
        <tbody>
          {rows.map((alliance) => (
            <tr key={alliance.seed} className={alliance.seed === currentSeed ? "selection-current" : undefined}>
              <td>{alliance.seed}</td>
              {pickHeadings.map((heading, slot) => (
                <td key={heading}>{alliance.picks[slot] ?? <span className="muted">—</span>}</td>
              ))}
              {extra && <td>{extra(alliance.seed)}</td>}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function NotStarted({
  settings,
  canRun,
  onStarted,
}: {
  settings: EventSettings | null;
  canRun: boolean;
  onStarted: (view: SelectionView) => void;
}) {
  const { error, busy, run } = useAction();
  const count = settings?.numAlliances ?? 0;
  const emptyRows = Array.from({ length: count }, (_, index) => ({ seed: index + 1, picks: [] }));

  return (
    <Card title="聯盟選擇">
      <p className="muted">
        依目前資格賽排名開始，隊長由排名決定，每一步都會保存，可以復原。
        {settings && (
          <>
            {" "}
            {count} 個聯盟、{formatNames[settings.playoffFormat] ?? settings.playoffFormat}，在
            <Link href="/settings">活動設定</Link>修改。
          </>
        )}
      </p>
      <AllianceTable rows={emptyRows} teamsPerAlliance={settings?.teamsPerAlliance ?? 3} />
      {canRun && (
        <div className="actions">
          <button
            disabled={busy || !settings}
            onClick={() =>
              void run(async () => onStarted(await apiSend<SelectionView>("POST", "/api/v1/alliance-selection/start", {})))
            }
          >
            開始選擇
          </button>
        </div>
      )}
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}

function LiveSelection({
  view,
  canRun,
  onChange,
  onSaved,
  onCancelled,
}: {
  view: SelectionView;
  canRun: boolean;
  onChange: (view: SelectionView) => void;
  onSaved: () => void;
  onCancelled: () => void;
}) {
  const { error, busy, run } = useAction();
  const remaining = useCountdown(view.timerEndsAtMs);
  const act = (action: string, team?: number) =>
    run(async () => onChange(await apiSend<SelectionView>("POST", "/api/v1/alliance-selection/action", { action, team })));

  return (
    <Card title={view.complete ? "聯盟選擇完成" : `第 ${view.round} 輪，聯盟 ${view.currentSeed} 選人`}>
      {!view.complete && (
        <div className="selection-clock">
          <span className="selection-time" aria-live="off">
            {view.timerEndsAtMs ? `${remaining} 秒` : "計時未開始"}
          </span>
          <button className="secondary" disabled={busy} onClick={() => act("start_timer")}>
            開始計時
          </button>
          <button className="secondary" disabled={busy || !view.timerEndsAtMs} onClick={() => act("stop_timer")}>
            停止計時
          </button>
          <button className="secondary" disabled={busy} onClick={() => act("skip")}>
            時間到，跳過
          </button>
        </div>
      )}
      <AllianceTable rows={view.alliances} teamsPerAlliance={view.teamsPerAlliance} currentSeed={view.currentSeed} />
      {!view.complete && canRun && (
        <>
          <h3>可選隊伍</h3>
          <ul className="selection-teams">
            {view.available.map((candidate) => (
              <li key={candidate.team} className={candidate.declined ? "selection-declined" : undefined}>
                <span>#{candidate.rank}</span>
                <strong>{candidate.team}</strong>
                {candidate.declined ? (
                  <span className="badge warn">已拒絕</span>
                ) : (
                  <>
                    <button disabled={busy} onClick={() => act("accept", candidate.team)}>
                      接受
                    </button>
                    <button className="secondary" disabled={busy} onClick={() => act("decline", candidate.team)}>
                      拒絕
                    </button>
                  </>
                )}
                <button
                  className="secondary small"
                  disabled={busy}
                  title="隊伍未到場"
                  onClick={() => {
                    if (window.confirm(`確定隊伍 ${candidate.team} 未到場，要移出名單？`)) {
                      void act("withdraw", candidate.team);
                    }
                  }}
                >
                  未到場
                </button>
              </li>
            ))}
          </ul>
        </>
      )}
      {canRun && (
        <div className="actions">
          <button className="secondary" disabled={busy || !view.canUndo} onClick={() => act("undo")}>
            復原上一步
          </button>
          {view.complete && (
            <button
              disabled={busy}
              onClick={() =>
                run(async () => {
                  await apiSend("POST", "/api/v1/alliance-selection/finish");
                  onSaved();
                })
              }
            >
              儲存聯盟
            </button>
          )}
          <button
            className="secondary"
            disabled={busy}
            onClick={() => {
              if (window.confirm("確定要取消這次聯盟選擇？目前的選擇會全部消失。")) {
                void run(async () => {
                  await apiSend("DELETE", "/api/v1/alliance-selection");
                  onCancelled();
                });
              }
            }}
          >
            取消選擇
          </button>
        </div>
      )}
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}

/** Saved alliances. A backup team that has not played can still be taken back. */
function SavedAlliances({
  alliances,
  teamsPerAlliance,
  canEdit,
  canBuild,
  bracketBuilt,
  onChanged,
  onBuild,
}: {
  alliances: OfficialAlliance[];
  teamsPerAlliance: number;
  canEdit: boolean;
  canBuild: boolean;
  bracketBuilt: boolean;
  onChanged: () => void;
  onBuild: () => void;
}) {
  const { error, busy, run } = useAction();
  const backupsOf = (seed: number) => alliances.find((alliance) => alliance.seed === seed)?.backups ?? [];

  return (
    <Card title="聯盟">
      <AllianceTable
        rows={alliances}
        teamsPerAlliance={Math.max(teamsPerAlliance, ...alliances.map((alliance) => alliance.picks.length))}
        extra={(seed) =>
          backupsOf(seed).map((team) => (
            <span key={team} className="selection-backup">
              {team}
              {canEdit && (
                <button
                  className="secondary small"
                  disabled={busy}
                  onClick={() => {
                    if (window.confirm(`確定要移除聯盟 ${seed} 的替補 ${team}？`)) {
                      void run(async () => {
                        await apiSend("DELETE", `/api/v1/alliances/${seed}/backups/${team}`);
                        onChanged();
                      });
                    }
                  }}
                >
                  移除
                </button>
              )}
            </span>
          ))
        }
      />
      {bracketBuilt ? (
        <p>
          聯盟賽賽圖與賽程已建立。<Link href="/event/schedule?type=playoff">查看聯盟賽賽程</Link>
        </p>
      ) : (
        <p className="muted">聯盟已儲存，還沒有建立聯盟賽賽程。</p>
      )}
      {canBuild && (
        <div className="actions">
          <button className={bracketBuilt ? "secondary" : undefined} onClick={onBuild}>
            {bracketBuilt ? "重新設定聯盟賽時間" : "建立聯盟賽賽程"}
          </button>
        </div>
      )}
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}
