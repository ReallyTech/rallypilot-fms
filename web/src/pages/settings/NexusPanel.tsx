import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { apiGet, apiSend } from "../../api";
import { translate } from "../../messages";
import { Card, ErrorText, useAction } from "../../ui";
import { SecretField } from "../publishing/PublishingPage";

interface NexusSettings {
  enabled: boolean;
  eventCode: string;
  /** Only sent when changed: undefined keeps the stored key, "" clears it. */
  apiKey?: string;
  apiKeySet: boolean;
  autoQueue: boolean;
  autoQueueKey?: string;
  autoQueueKeySet: boolean;
  lineups: boolean;
}

type LineupState = "none" | "off" | "missing" | "waiting" | "synced" | "manual" | "error";

export interface NexusStatus {
  enabled: boolean;
  eventCode?: string;
  baseUrl: string;
  reading: boolean;
  lastFetchMs?: number;
  fetchError?: string;
  nowQueuing?: string;
  matches: number;
  announcements: number;
  pits: number;
  autoQueue: { enabled: boolean; event?: string; match?: string; ok: boolean; declined?: boolean; reply?: string; atMs?: number };
  lineup: { matchKey?: string; label?: string; state: LineupState; message?: string; teams: number[]; appliedAtMs?: number };
}

export const lineupLabels: Record<LineupState, string> = {
  none: "沒有等待開賽的練習賽或聯盟賽",
  off: "未啟用 Nexus 名單",
  missing: "Nexus 沒有這場",
  waiting: "Nexus 尚未填名單",
  synced: "已套用 Nexus 名單",
  manual: "已手動修改，不跟 Nexus 同步",
  error: "Nexus 名單無法套用",
};

/** The same states after the "Nexus：" prefix of the match page badge. */
const badgeLabels: Record<LineupState, string> = {
  none: "",
  off: "",
  missing: "沒有這場",
  waiting: "尚未填名單",
  synced: "名單已同步",
  manual: "名單已手動修改",
  error: "名單無法套用",
};

const autoQueueLabels: Record<string, string> = {
  "match-start": "開賽",
  "post-scores": "公布成績",
  "break-start": "休息開始",
  "break-end": "休息結束",
};

const statusPollMs = 3000;

/**
 * The only addresses Nexus hands a new AutoQueue key back to, as its key page
 * lists them. Opened from anywhere else, the console asks for the key to be
 * copied from Nexus instead.
 */
const keyReturnOrigins = [
  "http://localhost:8080",
  "http://localhost:6001",
  "http://10.0.100.5:8080",
  "http://localhost:3000",
  "http://localhost:4000",
  "http://localhost:4200",
];

/** Polls the Nexus status; a zero delay means the caller has no use for it. */
export function useNexusStatus(delayMs: number) {
  const [status, setStatus] = useState<NexusStatus | null>(null);
  useEffect(() => {
    if (delayMs <= 0) return undefined;
    let active = true;
    let timer: number | undefined;
    async function poll() {
      try {
        const next = await apiGet<NexusStatus>("/api/v1/nexus/status");
        if (active) setStatus(next);
      } catch {
        if (active) setStatus(null);
      } finally {
        if (active) timer = window.setTimeout(poll, delayMs);
      }
    }
    void poll();
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, [delayMs]);
  return status;
}

/** The last AutoQueue event did not reach Nexus; one Nexus took and declined is not a fault. */
function autoQueueFailed(status: NexusStatus): boolean {
  const { atMs, ok, declined } = status.autoQueue;
  return Boolean(atMs) && !ok && !declined;
}

/** ok, warn or bad for a status dot; null while Nexus is off. */
export function nexusHealth(status: NexusStatus | null): "ok" | "warn" | "bad" | null {
  if (!status?.enabled) return null;
  if (status.fetchError || autoQueueFailed(status)) return "bad";
  return status.lineup.state === "error" ? "warn" : "ok";
}

/** The lineup badge on the match page, with a way back to the Nexus lineup. */
export function NexusLineupBadge() {
  const status = useNexusStatus(5000);
  const follow = useAction();
  if (!status?.enabled) return null;
  const { lineup } = status;
  const failed = status.fetchError || autoQueueFailed(status);
  if (lineup.state === "none" || lineup.state === "off") {
    return failed ? (
      <span className="badge danger" title={translate(status.fetchError || status.autoQueue.reply)}>
        Nexus 連線異常
      </span>
    ) : null;
  }
  const tone = lineup.state === "synced" ? "ok" : lineup.state === "error" ? "danger" : "warn";
  return (
    <>
      <span className={`badge ${tone}`} title={translate(lineup.message || status.fetchError)}>
        Nexus：{badgeLabels[lineup.state]}
      </span>
      {lineup.state === "manual" && lineup.matchKey && (
        <button
          className="secondary small"
          disabled={follow.busy}
          onClick={() =>
            void follow.run(() => apiSend("POST", `/api/v1/nexus/lineups/${encodeURIComponent(lineup.matchKey!)}/follow`))
          }
        >
          改回 Nexus 名單
        </button>
      )}
      {lineup.state === "error" && lineup.message && <span className="error">{translate(lineup.message)}</span>}
      <ErrorText>{follow.error}</ErrorText>
    </>
  );
}

function timeText(ms?: number) {
  return ms ? new Date(ms).toLocaleTimeString() : "—";
}

/** Nexus for FRC, in the 自動化 tab: AutoQueue, lineups and pit information. */
export function NexusPanel() {
  const [settings, setSettings] = useState<NexusSettings | null>(null);
  const [message, setMessage] = useState("");
  const status = useNexusStatus(statusPollMs);
  const { error, busy, run } = useAction();

  useEffect(() => {
    void run(async () => {
      const loaded = await apiGet<NexusSettings>("/api/v1/nexus/settings");
      if (!loaded.eventCode) {
        // Most events use their TBA code in Nexus too.
        const publishing = await apiGet<{ tba: { eventCode: string } }>("/api/v1/publishing/settings").catch(() => null);
        loaded.eventCode = publishing?.tba.eventCode ?? "";
      }
      setSettings(loaded);
    });
  }, [run]);

  // Nexus hands the AutoQueue key to the page that opened it, which saves it at once.
  const baseUrl = status?.baseUrl;
  useEffect(() => {
    if (!baseUrl) return undefined;
    const origin = new URL(baseUrl).origin;
    function receive(event: MessageEvent) {
      if (event.origin !== origin || typeof event.data !== "string" || !event.data) return;
      const key = event.data;
      setSettings((current) => (current ? { ...current, autoQueue: true, autoQueueKey: key } : current));
      setMessage("已取得 AutoQueue 金鑰，請按儲存");
    }
    window.addEventListener("message", receive);
    return () => window.removeEventListener("message", receive);
  }, [baseUrl]);

  if (!settings) {
    return (
      <Card title="Nexus">
        <ErrorText>{error}</ErrorText>
        {!error && "載入中"}
      </Card>
    );
  }
  const change = (fields: Partial<NexusSettings>) => {
    setMessage("");
    setSettings({ ...settings, ...fields });
  };

  function save(event: FormEvent) {
    event.preventDefault();
    setMessage("");
    void run(async () => {
      setSettings(await apiSend<NexusSettings>("PUT", "/api/v1/nexus/settings", settings));
      setMessage("已儲存");
    });
  }

  const eventCode = settings.eventCode.trim().toLowerCase();
  // A different Nexus, such as tools/nexus-sim, answers any address.
  const keyComesBack = baseUrl !== "https://frc.nexus" || keyReturnOrigins.includes(location.origin);

  function generate() {
    if (!baseUrl) return;
    window.open(`${baseUrl}/event/${encodeURIComponent(eventCode)}/auto-queue?fms=true`, "nexus-auto-queue", "width=520,height=720");
  }

  return (
    <div className="split-layout automation-section">
      <form className="split-main" onSubmit={save}>
        <Card title="Nexus for FRC">
          <p className="muted">
            Nexus 是排隊志工和隊伍用的雲端工具（frc.nexus），需要網路。連不上時比賽照常進行。
          </p>
          <label className="check">
            <input type="checkbox" checked={settings.enabled} onChange={(event) => change({ enabled: event.target.checked })} />
            啟用 Nexus
          </label>
          <Field label="Nexus 活動代碼">
            <input
              value={settings.eventCode}
              placeholder="2026casf"
              onChange={(event) => change({ eventCode: event.target.value })}
            />
          </Field>
          <SecretField
            label="Nexus API 金鑰"
            value={settings.apiKey}
            configured={settings.apiKeySet}
            onChange={(apiKey) => change({ apiKey })}
          />
          <p className="muted">
            讀取名單、公告和維修區位置用。用自己的帳號到 <a href="https://frc.nexus/api" target="_blank" rel="noreferrer">frc.nexus/api</a> 申請。
          </p>
        </Card>
        <Card title="AutoQueue">
          <p className="muted">開賽、公布成績和休息倒數開始、結束時通知 Nexus，讓它自動推進排隊並通知隊伍。測試賽不送。</p>
          <label className="check">
            <input type="checkbox" checked={settings.autoQueue} onChange={(event) => change({ autoQueue: event.target.checked })} />
            啟用 AutoQueue
          </label>
          <SecretField
            label="AutoQueue 金鑰"
            value={settings.autoQueueKey}
            configured={settings.autoQueueKeySet}
            onChange={(autoQueueKey) => change({ autoQueueKey })}
          />
          {keyComesBack ? (
            <p className="publish-actions">
              <button type="button" className="secondary" disabled={!eventCode || !baseUrl} onClick={generate}>
                產生
              </button>
              <span className="muted">在跳出的 Nexus 視窗用裝置帳號登入並給予排隊組長（Lead queuer）權限，金鑰會自動填回。</span>
            </p>
          ) : (
            <p className="muted">
              Nexus 只會把金鑰自動傳回 http://localhost:8080 或 http://10.0.100.5:8080 開啟的後台。從這個位址請
              {eventCode && baseUrl ? (
                <a href={`${baseUrl}/event/${encodeURIComponent(eventCode)}/auto-queue`} target="_blank" rel="noreferrer">
                  開啟 Nexus 金鑰頁
                </a>
              ) : (
                "先填活動代碼，再開啟 Nexus 金鑰頁"
              )}
              ，用排隊組長（Lead queuer）權限登入，把金鑰複製貼到上面。
            </p>
          )}
        </Card>
        <Card title="名單">
          <label className="check">
            <input type="checkbox" checked={settings.lineups} onChange={(event) => change({ lineups: event.target.checked })} />
            練習賽和聯盟賽套用 Nexus 名單
          </label>
          <p className="muted">
            載入時和開賽前自動套用排隊志工在 Nexus 填的名單。場控手動改過的那場不再同步，可在比賽控制按「改回 Nexus 名單」。聯盟賽的替補仍要在比賽控制確認。
          </p>
        </Card>
        <div className="settings-save">
          <button disabled={busy}>儲存</button>
          <span role="status" className="ok-text">
            {message}
          </span>
          <ErrorText>{error}</ErrorText>
        </div>
      </form>
      <div className="split-side">
        <NexusStatusCard status={status} />
      </div>
    </div>
  );
}

function NexusStatusCard({ status }: { status: NexusStatus | null }) {
  const refresh = useAction();
  let badge: ReactNode;
  if (!status) badge = <span className="badge">讀取中</span>;
  else if (!status.enabled) badge = <span className="badge">未啟用</span>;
  else if (!status.reading) badge = <span className="badge">只送 AutoQueue</span>;
  else if (status.fetchError) badge = <span className="badge danger">讀取失敗</span>;
  else badge = <span className="badge ok">已連線</span>;
  const { autoQueue, lineup } = status ?? { autoQueue: null, lineup: null };
  return (
    <Card title="Nexus 狀態">
      <p className="badges">{badge}</p>
      <ErrorText>{translate(status?.fetchError)}</ErrorText>
      {status?.enabled && (
        <dl className="system-facts">
          {status.reading && (
            <>
              <dt>上次讀取</dt>
              <dd>{timeText(status.lastFetchMs)}</dd>
              <dt>正在排隊</dt>
              <dd>{status.nowQueuing || "—"}</dd>
              <dt>資料</dt>
              <dd>
                {status.matches} 場、{status.announcements} 則公告、{status.pits} 個維修區位置
              </dd>
            </>
          )}
          <dt>AutoQueue</dt>
          <dd>
            {!autoQueue?.enabled
              ? "未啟用"
              : autoQueue.atMs
                ? `${timeText(autoQueue.atMs)} ${autoQueueLabels[autoQueue.event ?? ""] ?? autoQueue.event}${autoQueue.match ? ` ${autoQueue.match}` : ""}：${autoQueue.ok ? "成功" : autoQueue.declined ? "Nexus 未推進排隊" : "失敗"}`
                : "尚未送出"}
            {autoQueue?.atMs && autoQueue.reply ? (
              <span className={autoQueue.ok || autoQueue.declined ? "muted" : "error"}> · {translate(autoQueue.reply)}</span>
            ) : null}
          </dd>
          <dt>名單</dt>
          <dd>
            {lineup ? lineupLabels[lineup.state] : "—"}
            {lineup?.label && ` · ${lineup.label}`}
            {lineup?.message && <span className="error"> · {translate(lineup.message)}</span>}
          </dd>
        </dl>
      )}
      {status?.reading && (
        <button
          className="secondary"
          disabled={refresh.busy}
          onClick={() => void refresh.run(() => apiSend("POST", "/api/v1/nexus/refresh"))}
        >
          立即讀取
        </button>
      )}
      <ErrorText>{refresh.error}</ErrorText>
      <p className="muted">資料來源：<a href="https://frc.nexus" target="_blank" rel="noreferrer">Nexus for FRC</a></p>
    </Card>
  );
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="settings-field">
      <span>{label}</span>
      {children}
    </label>
  );
}
