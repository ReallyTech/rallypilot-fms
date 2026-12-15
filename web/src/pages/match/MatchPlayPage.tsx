import { useEffect, useState } from "react";
import { ApiError, apiGet, apiSend, fieldCommand, type User } from "../../api";
import { useRedOnLeft } from "../../displays/data";
import {
  useField,
  type AudienceMode,
  type Condition,
  type FieldSnapshot,
  type FieldState,
  type MatchState,
  type NetworkStatus,
  type StationSnapshot,
} from "../../field";
import { phaseLabel } from "../../phaseLabels";
import { Link } from "../../router";
import { askConfirm, Card, ErrorText, can, useAction } from "../../ui";
import { AllianceStations, type AllianceColor, type LineupDraft } from "./AllianceStations";
import { MatchListPanel } from "./MatchListPanel";
import { ScorePanel } from "./ScorePanel";
import "./playcontrol.css";
import { translate } from "../../messages";
import { tiebreakText } from "../../playoffOutcome";
import { ServiceStrip, statusPath, useServiceStatus, watchesServices } from "../status/ServiceStatus";
import { NexusLineupBadge } from "../settings/NexusPanel";
import { BreakControl } from "../alliance/BreakControl";
import type { StationMode } from "../../field";
import { fieldMatchLabel, matchName } from "../../matchName";

/** How often match control rereads the access point and router, beside the field's own network state. */
const networkPollMs = 3000;

/** How long start stays disabled after a reset, so a double click cannot start the match. */
const resetStartLockMs = 1500;

const stateLabels: Record<FieldState, string> = {
  idle: "未載入比賽",
  pre_start: "等待連線",
  running: "比賽中",
  post_match: "比賽結束",
};

const stageLabels: Record<MatchState["stage"], string> = {
  none: "沒有比賽",
  playing: "待開賽或比賽中",
  review: "審核中",
  committed: "已提交，待公布",
  finished: "測試賽結束",
};

const networkLabels: Record<NetworkStatus, string> = {
  configuring: "場地網路設定中",
  ready: "場地網路就緒",
  failed: "場地網路設定失敗",
};

const networkBadgeClasses: Record<NetworkStatus, string> = {
  configuring: "badge warn",
  ready: "badge ok",
  failed: "badge danger",
};

/** Problem type the server uses when a lineup brings in a team from outside the alliance. */
const backupConfirmationProblem = "backup-confirmation";

function minutesAndSeconds(seconds: number): string {
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
}

/** Whether the event is keeping to its schedule, like Cheesy Arena's line under its buttons. */
function ScheduleLine({ match }: { match: MatchState | undefined }) {
  const schedule = match?.schedule;
  if (!schedule || (!schedule.cycleSeconds && !schedule.latenessKnown)) return null;
  const delta = schedule.cycleDeltaSeconds ?? 0;
  const late = schedule.minutesLate ?? 0;
  return (
    <div className="schedule-line">
      <span>
        {schedule.cycleSeconds
          ? `上一場週期 ${minutesAndSeconds(schedule.cycleSeconds)}（比預定${delta > 0 ? "慢" : "快"} ${minutesAndSeconds(Math.abs(delta))}）`
          : "上一場週期：—"}
      </span>
      {schedule.latenessKnown && (
        <span className={late > 0 ? "late" : late < 0 ? "early" : "on-time"}>
          {late > 0 ? `目前落後 ${late} 分鐘` : late < 0 ? `目前提早 ${-late} 分鐘` : "目前準時"}
        </span>
      )}
    </div>
  );
}

export function MatchPlayPage({ user }: { user: User | null }) {
  const { snapshot, match, connected } = useField();
  const [editingScore, setEditingScore] = useState(false);
  if (!snapshot) {
    return <Card>{connected ? "等待場地資料" : "連線到場地中"}</Card>;
  }
  return (
    <div className="match-play">
      <MatchListPanel user={user} />
      <div className="match-play-main">
        {watchesServices(user) && <ServiceStrip />}
        <FieldControl
          user={user}
          snapshot={snapshot}
          match={match}
          connected={connected}
          editingScore={editingScore}
          onToggleScore={() => setEditingScore(!editingScore)}
        />
        <ScheduleLine match={match} />
        {editingScore && match?.match && <ScorePanel user={user} state={match} />}
      </div>
      <AuxiliaryPanel user={user} snapshot={snapshot} match={match} />
    </div>
  );
}

interface FieldControlProps {
  user: User | null;
  snapshot: FieldSnapshot;
  match?: MatchState;
  connected: boolean;
  editingScore: boolean;
  onToggleScore: () => void;
}

/** The top strip, both alliances and every match button, kept together so none is out of reach. */
function FieldControl({ user, snapshot, match, connected, editingScore, onToggleScore }: FieldControlProps) {
  const canRun = can(user, "fta", "scorekeeper");
  const canStop = canRun || can(user, "head_ref");
  const keeper = can(user, "scorekeeper");
  // Only the match controller and the head referee correct a score here.
  const canEditScore = can(user, "scorekeeper", "head_ref");
  const redOnLeft = useRedOnLeft();
  const sides: AllianceColor[] = redOnLeft ? ["red", "blue"] : ["blue", "red"];
  const { services } = useServiceStatus(networkPollMs);
  const networkService = services?.find((service) => service.id === "network");
  const [problem, setProblem] = useState<{ message: string; conditions: Condition[] } | null>(null);
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState("");
  // Reset and start share a place, so start waits a moment after a reset and a
  // double click cannot start the match straight away.
  const [justReset, setJustReset] = useState(false);
  useEffect(() => {
    if (!justReset) return;
    const timer = window.setTimeout(() => setJustReset(false), resetStartLockMs);
    return () => window.clearTimeout(timer);
  }, [justReset]);
  const lineupState = useLineup(snapshot, match, canRun);
  const previewMode = usePreviewMode(canRun);
  const state = snapshot.state;
  const stage = match?.stage ?? "none";
  const preMatch = state === "pre_start";
  const confirmed = match?.score.confirmed ?? false;
  const awaitingResult = stage === "review" || stage === "committed";
  // An aborted match is reviewed like any other; committing its score needs a reason.
  const abortedInReview = snapshot.aborted && awaitingResult;
  const hasCards = Object.values(match?.score.cards ?? {}).some(Boolean);
  const needsNote = hasCards || abortedInReview;
  // An aborted match or a finished test match has no result to post; resetting replays it.
  const resettable = state === "post_match" && !awaitingResult;
  const panels = match?.score.panels;
  // Scoring tablets and the head referee normally submit first. A volunteer may
  // already have left for their next job, so the scorekeeper is asked before
  // committing without them rather than being blocked.
  const missing: string[] = [];
  const panelsWaiting =
    !!panels && (panels.red.submitted < panels.red.connected || panels.blue.submitted < panels.blue.connected);
  if (panels) {
    for (const [name, count] of [
      ["紅方", panels.red],
      ["藍方", panels.blue],
    ] as const) {
      if (count.submitted < count.connected) missing.push(`${name}記分平板只有 ${count.submitted}／${count.connected} 台送出`);
    }
  }
  if (!confirmed) missing.push("主裁判尚未確認分數");
  const canPost =
    keeper && (stage === "committed" || (stage === "review" && (!needsNote || note.trim() !== "")));

  async function perform(action: () => Promise<unknown>) {
    setBusy(true);
    setProblem(null);
    try {
      await action();
    } catch (failure) {
      setProblem({
        message: failure instanceof Error ? failure.message : "指令失敗",
        conditions: failure instanceof ApiError ? failure.conditions : [],
      });
    } finally {
      setBusy(false);
    }
  }
  const send = (body: Record<string, unknown>) => perform(() => fieldCommand(body));
  const confirmThen = async (question: string, body: Record<string, unknown>) => {
    if (await askConfirm(question)) void send(body);
  };

  /** Commits the reviewed score and posts it in one step; a committed match only needs posting. */
  async function commitAndPost() {
    const anyway = stage === "review" && missing.length > 0;
    if (
      anyway &&
      !await askConfirm(
        `以下還沒完成：\n${missing.map((item) => `・${item}`).join("\n")}\n\n記分員或主裁判可能已經離開位置。確定不等他們，直接提交並公布？`,
      )
    ) {
      return;
    }
    void perform(async () => {
      if (stage === "review") await apiSend("POST", "/api/v1/match/commit", { note, anyway });
      await apiSend("POST", "/api/v1/match/post");
      setNote("");
    });
  }

  async function toggleBypass(station: StationSnapshot) {
    if (state === "running" && station.bypass && !await askConfirm(`恢復啟用 ${station.station}？`)) return;
    void send({ command: "set_bypass", station: station.station, bypass: !station.bypass });
  }

  const conditions = preMatch && !snapshot.canStart ? snapshot.startConditions : [];
  // The access point can fail after it was programmed, so its live status wins over "ready".
  const deviceError = networkService?.level === "bad" ? translate(networkService.detail) || "設備回報錯誤" : "";
  const networkBadge = snapshot.network && (deviceError && snapshot.network !== "failed"
    ? { className: "badge danger", text: `場地網路錯誤：${deviceError}` }
    : {
        className: networkBadgeClasses[snapshot.network],
        text: networkLabels[snapshot.network] + (snapshot.networkError ? `：${translate(snapshot.networkError)}` : ""),
      });

  return (
    <>
      <Scorebar snapshot={snapshot} match={match} sides={sides} connected={connected} />
      <AllianceStations
        snapshot={snapshot}
        sides={sides}
        teamsPerAlliance={lineupState.teamsPerAlliance}
        lineup={lineupState.draft}
        lineupEditable={lineupState.editable && !busy}
        lineupLockedReason={lineupState.lockedReason}
        onLineupChange={lineupState.change}
        canBypass={canRun}
        busy={busy}
        onBypass={toggleBypass}
      />
      <section className="card match-buttons" aria-label="比賽控制按鈕">
        {/* Laid out like Cheesy Arena, with the result buttons stacked at the
            right so committing, discarding and editing sit together. */}
        <div className="primary-buttons">
          <button
            className="secondary big"
            disabled={!canRun || busy || !preMatch}
            onClick={() => void perform(() => apiSend("PUT", "/api/v1/presentation", { audience: previewMode }))}
          >
            顯示賽前介紹
          </button>
          {resettable ? (
            <button
              className="go big"
              disabled={!canRun || busy}
              onClick={() => {
                setJustReset(true);
                void send({ command: "reset" });
              }}
            >
              重設場地
            </button>
          ) : (
            <button
              className="go big"
              disabled={!canRun || busy || justReset || !preMatch || !snapshot.canStart}
              onClick={() => void send({ command: "start" })}
            >
              開始比賽
            </button>
          )}
          <button
            className="big"
            disabled={busy || !canPost}
            title={stage === "review" && missing.length > 0 ? `尚未完成：${missing.join("、")}` : undefined}
            onClick={commitAndPost}
          >
            提交並公布
          </button>
        </div>
        <div className="secondary-buttons">
          <button
            className="secondary"
            disabled={busy || !lineupState.editable || !lineupState.changed}
            title={lineupState.lockedReason || undefined}
            onClick={() => void perform(lineupState.apply)}
          >
            替換隊伍
          </button>
          <button
            className="danger"
            disabled={!canStop || busy || state !== "running"}
            onClick={() => confirmThen("確定要中止比賽？", { command: "abort" })}
          >
            中止比賽
          </button>
          <button
            className={snapshot.fieldIO?.fieldVolunteers ? "field-reset-on" : "secondary"}
            disabled={!canStop || busy || state === "running"}
            aria-pressed={snapshot.fieldIO?.fieldVolunteers ?? false}
            onClick={() => void send({ command: "field_volunteers", on: !snapshot.fieldIO?.fieldVolunteers })}
          >
            燈號：計分中
          </button>
          <button
            className={snapshot.fieldIO?.fieldReset ? "field-reset-on" : "secondary"}
            disabled={!canStop || busy || state === "running"}
            aria-pressed={snapshot.fieldIO?.fieldReset ?? false}
            onClick={() => void send({ command: "field_reset", on: !snapshot.fieldIO?.fieldReset })}
          >
            燈號：可重置
          </button>
          <button
            className="secondary"
            disabled={!keeper || busy || !awaitingResult}
            onClick={async () => {
              if (await askConfirm("確定要捨棄這場成績？同一場會重新載入，準備重賽。")) {
                void perform(() => apiSend("POST", "/api/v1/match/discard"));
              }
            }}
          >
            捨棄成績
          </button>
          {canEditScore && (
            <button
              className={editingScore ? "" : "secondary"}
              disabled={!match?.match}
              aria-pressed={editingScore}
              onClick={onToggleScore}
            >
              編輯成績
            </button>
          )}
        </div>
        {abortedInReview && (
          <p className="abort-notice" role="status">
            <b>本場比賽已中止。</b>
            可以照常審查，再「提交並公布」中止時的成績（需填寫原因），或按「捨棄成績」重賽同一場。
          </p>
        )}
        {stage === "review" && (
          <div className="review-row">
            <span className={confirmed ? "badge ok" : "badge warn"}>
              {confirmed ? `主裁判已確認（${match?.score.confirmedBy}）` : "等待主裁判確認"}
            </span>
            {panels && (panels.red.connected > 0 || panels.blue.connected > 0) && (
              <span className={panelsWaiting ? "badge warn" : "badge ok"}>
                記分平板：紅 {panels.red.submitted}/{panels.red.connected}・藍 {panels.blue.submitted}/
                {panels.blue.connected}
              </span>
            )}
            {match?.outcome?.reason && (
              <span className="badge warn">{tiebreakText(match.outcome.winner, match.outcome.reason, true)}</span>
            )}
            {can(user, "head_ref") && !confirmed && (
              <button
                className="small"
                disabled={busy}
                onClick={() => void perform(() => apiSend("POST", "/api/v1/match/confirm"))}
              >
                確認分數
              </button>
            )}
            {keeper && (
              <input
                aria-label="提交備註"
                placeholder={
                  abortedInReview ? "比賽已中止，提交時必須說明原因" : hasCards ? "有判牌，必須填寫備註" : "備註（選填）"
                }
                value={note}
                onChange={(event) => setNote(event.target.value)}
              />
            )}
          </div>
        )}
        {preMatch && (
          <div className="condition-row">
            {networkBadge && <span className={networkBadge.className}>{networkBadge.text}</span>}
            {snapshot.network && (
              <button
                className="secondary small"
                disabled={!canRun || busy || snapshot.network === "configuring"}
                title="重新設定基地台和路由器，用於設定失敗或機器人連不上時"
                onClick={() => void send({ command: "reset_network" })}
              >
                重設網路
              </button>
            )}
            <span className="muted">開始條件：</span>
            {conditions.length === 0 ? (
              <span className="badge ok">全部就緒</span>
            ) : (
              conditions.map((condition) => (
                <span key={`${condition.code}-${condition.station ?? ""}`} className="badge warn">
                  {translate(condition.message)}
                </span>
              ))
            )}
          </div>
        )}
        {problem && (
          <div role="alert" className="condition-row">
            <span className="error">{problem.message}</span>
            {problem.conditions.map((condition) => (
              <span key={`${condition.code}-${condition.station ?? ""}`} className="badge danger">
                {condition.message}
              </span>
            ))}
          </div>
        )}
        <ErrorText>{lineupState.error}</ErrorText>
      </section>
    </>
  );
}

function Scorebar({
  snapshot,
  match,
  sides,
  connected,
}: {
  snapshot: FieldSnapshot;
  match?: MatchState;
  sides: AllianceColor[];
  connected: boolean;
}) {
  const label = (match?.match && matchName(match.match)) ?? (snapshot.matchType ? fieldMatchLabel(snapshot.matchType, snapshot.matchNumber) : "—");
  const status =
    snapshot.state === "running" && snapshot.phase
      ? phaseLabel(snapshot.phase)
      : snapshot.state === "pre_start" && snapshot.canStart
        ? "可以開始"
        : stateLabels[snapshot.state];
  return (
    <section className="card scorebar" aria-live="polite">
      <div>
        <span className="scorebar-label">比賽</span>
        <span className="scorebar-mid">
          {label}
          {match?.playNumber && match.playNumber > 1 ? `（第 ${match.playNumber} 次）` : ""}
        </span>
      </div>
      <div>
        <span className="scorebar-label">狀態</span>
        <span className="scorebar-mid">{status}</span>
        {snapshot.aborted && <span className="badge danger">已中止</span>}
        {!connected && <span className="badge danger">與伺服器斷線</span>}
      </div>
      <div>
        <span className="scorebar-label">時間</span>
        <span className="scorebar-big">{formatClock(snapshot.secondsRemaining)}</span>
      </div>
      {sides.map((color) => (
        <div key={color} className={`scorebar-${color}`}>
          <span className="scorebar-label">{color === "red" ? "紅方" : "藍方"}</span>
          <span className="scorebar-big">{match?.score[color].score ?? 0}</span>
        </div>
      ))}
    </section>
  );
}

function formatClock(totalSeconds: number): string {
  const minutes = Math.floor(totalSeconds / 60);
  return `${minutes}:${String(totalSeconds % 60).padStart(2, "0")}`;
}

/** The key the server gives an unscheduled test match. */
const testMatchKey = "test";

/**
 * The team inputs. Practice, test and playoff lineups can change before the match starts;
 * a qualification lineup is fixed by the schedule.
 */
function useLineup(snapshot: FieldSnapshot, match: MatchState | undefined, canRun: boolean) {
  const [draft, setDraft] = useState<LineupDraft>({});
  const [matchType, setMatchType] = useState("");
  const [played, setPlayed] = useState(false);
  const [teamsPerAlliance, setTeamsPerAlliance] = useState(3);
  const [error, setError] = useState("");
  const matchKey = match?.match?.key;
  const loadedTeams = match?.match?.teams ?? [];

  useEffect(() => {
    setDraft({});
    setError("");
    if (!matchKey) return;
    apiGet<{ matches: { key: string; type: string; winner?: string }[] }>("/api/v1/matches")
      .then((data) => {
        const loaded = data.matches.find((entry) => entry.key === matchKey);
        setMatchType(loaded?.type ?? "test");
        setPlayed(Boolean(loaded?.winner));
      })
      .catch(() => undefined);
  }, [matchKey, loadedTeams.join(",")]);

  useEffect(() => {
    apiGet<{ teamsPerAlliance: number }>("/api/v1/event")
      .then((settings) => setTeamsPerAlliance(settings.teamsPerAlliance))
      .catch(() => undefined);
  }, []);

  const qualification = matchType === "qualification";
  const editable = Boolean(matchKey) && canRun && !qualification && snapshot.state === "pre_start";
  // Says why the team boxes cannot be typed in, so a fixed lineup does not look broken.
  const lockedReason = !matchKey || editable ? "" : qualification ? "資格賽依賽程，不能換隊" : "";
  const stations = snapshot.stations.map((station) => station.station);
  const nextTeams = stations.map((station, index) =>
    draft[station] !== undefined ? Number(draft[station]) || 0 : (loadedTeams[index] ?? 0),
  );
  const changed = nextTeams.some((team, index) => team !== (loadedTeams[index] ?? 0));

  async function apply() {
    if (!matchKey) return;
    if (matchKey === testMatchKey) {
      // A test match is not on the schedule, so it loads again with the new teams.
      await fieldCommand({
        command: "load_match",
        match: { type: "test", number: snapshot.matchNumber, teams: nextTeams },
      });
      setDraft({});
      return;
    }
    const lineup = { key: matchKey, replay: played, teams: nextTeams };
    try {
      await apiSend("POST", "/api/v1/match/load", lineup);
    } catch (failure) {
      // A team from outside the alliance stays on it for good, so this asks first.
      if (!(failure instanceof ApiError && failure.problemType.endsWith(backupConfirmationProblem))) throw failure;
      if (!await askConfirm(`${failure.message}。確定要加入？`)) return;
      await apiSend("POST", "/api/v1/match/load", { ...lineup, confirmBackup: true });
    }
    setDraft({});
  }

  return {
    draft,
    editable,
    lockedReason,
    changed,
    teamsPerAlliance,
    error,
    apply,
    change: (station: string, team: string) => setDraft((current) => ({ ...current, [station]: team })),
  };
}

/** The preview size the automatic switching uses, so the preview button matches it. */
function usePreviewMode(canRun: boolean): AudienceMode {
  const [mode, setMode] = useState<AudienceMode>("preview");
  useEffect(() => {
    if (!canRun) return;
    apiGet<{ loadPreview?: AudienceMode }>("/api/v1/displays/audience-rules")
      .then((rules) => setMode(rules.loadPreview === "preview_half" ? "preview_half" : "preview"))
      .catch(() => undefined);
  }, [canRun]);
  return mode;
}

const audienceModes: { mode: AudienceMode; label: string }[] = [
  { mode: "blank", label: "空白" },
  { mode: "logo", label: "Logo" },
  { mode: "logo_backdrop", label: "Logo（滿版）" },
  { mode: "preview", label: "賽前介紹（整頁）" },
  { mode: "preview_half", label: "賽前介紹（半頁）" },
  { mode: "match", label: "比賽" },
  { mode: "results", label: "賽果" },
  { mode: "bracket", label: "對戰表" },
  { mode: "rankings", label: "排名" },
  { mode: "alliance_selection", label: "聯盟選擇" },
  { mode: "break", label: "休息倒數" },
  { mode: "message", label: "訊息" },
];

const stackLightLabels: Record<string, string> = {
  red: "紅燈",
  blue: "藍燈",
  orange: "橘燈",
  green: "綠燈",
  buzzer: "蜂鳴器",
};

/** What the driver station screens can show, as match control offers them. */
const stationModes: { mode: StationMode; label: string }[] = [
  { mode: "match", label: "比賽（隊號與連線）" },
  { mode: "break", label: "休息倒數" },
  { mode: "logo", label: "Logo／頒獎" },
  { mode: "blank", label: "空白" },
  { mode: "field_reset", label: "場地重設" },
  { mode: "volunteers", label: "志工入場" },
];

/** Scoring, field equipment and the audience screen, below the controls. */
function AuxiliaryPanel({ user, snapshot, match }: { user: User | null; snapshot: FieldSnapshot; match?: MatchState }) {
  const { presentation } = useField();
  const canRun = can(user, "fta", "scorekeeper");
  const { error, busy, run } = useAction();
  const [title, setTitle] = useState("");
  const [subtitle, setSubtitle] = useState("");
  const showOnAudience = (body: Record<string, unknown>) => run(() => apiSend("PUT", "/api/v1/presentation", body));
  const stage = match?.stage ?? "none";

  return (
    <section className="card auxiliary-panel">
      <div>
        <h3>計分狀態</h3>
        <div className="badges">
          <span className="badge info">{stageLabels[stage]}</span>
          {stage === "review" && (
            <span className={match?.score.confirmed ? "badge ok" : "badge warn"}>
              {match?.score.confirmed ? "主裁判已確認" : "主裁判未確認"}
            </span>
          )}
        </div>
        <h3>場地設備</h3>
        <div className="badges">
          {/* The service strip above shows these to the field crew. */}
          {!watchesServices(user) &&
            (snapshot.noDriverStations ? (
              <span className="badge">不使用 Driver Station</span>
            ) : (
              <span className={snapshot.dsService.ready ? (snapshot.dsService.warning ? "badge warn" : "badge ok") : "badge danger"}>
                DS 服務
              </span>
            ))}
          {!watchesServices(user) && snapshot.fieldIO?.plcEnabled && (
            <span className={snapshot.fieldIO.plcHealthy ? "badge ok" : "badge danger"}>PLC</span>
          )}
          {!watchesServices(user) && snapshot.network && (
            <span className={networkBadgeClasses[snapshot.network]}>場地網路</span>
          )}
          {snapshot.fieldIO &&
            Object.entries(snapshot.fieldIO.stack)
              .filter(([, on]) => on)
              .map(([color]) => (
                <span key={color} className="badge info">
                  {stackLightLabels[color]}
                </span>
              ))}
        </div>
        {canRun && (
          <div className="automation-badges">
            <h3>Nexus 名單</h3>
            <div className="badges">
              <NexusLineupBadge />
            </div>
          </div>
        )}
        <p className="aux-links">
          {watchesServices(user) && <Link href={statusPath}>服務狀態</Link>}
          {can(user, "fta") && <Link href="/match/monitor">場地監控詳情</Link>}
          {can(user, "fta", "scorekeeper") && <Link href="/event/breaks">休息時段</Link>}
        </p>
      </div>
      <div>
        <h3>觀眾螢幕</h3>
        <p className="muted aux-note">
          {presentation?.resultMatchKey
            ? "公布後自動顯示賽果；選「賽果」會再顯示上一場公布的成績。"
            : "公布後自動顯示賽果。"}
        </p>
        <div className="audience-modes" role="radiogroup" aria-label="觀眾螢幕">
          {audienceModes.map(({ mode, label }) => (
            <label key={mode} className="check">
              <input
                type="radio"
                name="audience-mode"
                checked={presentation?.audience === mode}
                disabled={!canRun || busy || (mode === "results" && !presentation?.resultMatchKey)}
                onChange={() => void showOnAudience({ audience: mode })}
              />
              {label}
            </label>
          ))}
        </div>
        <h3>站位螢幕</h3>
        <p className="muted aux-note">載入、開賽、休息和場地燈號會自動切換。</p>
        <div className="audience-modes" role="radiogroup" aria-label="站位螢幕">
          {stationModes.map(({ mode, label }) => (
            <label key={mode} className="check">
              <input
                type="radio"
                name="station-mode"
                checked={(presentation?.station ?? "match") === mode}
                disabled={!canRun || busy}
                onChange={() => void showOnAudience({ station: mode })}
              />
              {label}
            </label>
          ))}
        </div>
      </div>
      <div className="aux-break">
        <BreakControl canRun={canRun} compact />
      </div>
      {canRun && (
        <div>
          <h3>訊息</h3>
          <label>
            標題
            <input value={title} onChange={(event) => setTitle(event.target.value)} />
          </label>
          <label>
            副標題
            <input value={subtitle} onChange={(event) => setSubtitle(event.target.value)} />
          </label>
          <div className="actions">
            <button
              className="secondary small"
              disabled={busy}
              onClick={() => void showOnAudience({ message: { title, subtitle }, audience: "message" })}
            >
              顯示訊息
            </button>
          </div>
          <h3>字幕</h3>
          <p className="muted aux-note">
            {presentation?.lowerThird.visible ? `播出中：${presentation.lowerThird.title}` : "目前沒有字幕"}
          </p>
          <div className="actions">
            <button
              className="secondary small"
              disabled={busy || !presentation?.lowerThird.visible}
              onClick={() => void showOnAudience({ lowerThird: { ...presentation?.lowerThird, visible: false } })}
            >
              隱藏字幕
            </button>
            <Link href="/event/lower-thirds">字幕清單</Link>
          </div>
        </div>
      )}
      <ErrorText>{error}</ErrorText>
    </section>
  );
}
