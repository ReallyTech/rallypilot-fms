import { useCallback, useEffect, useState, type FormEvent, type ReactNode } from "react";
import { apiGet, apiSend } from "../../api";
import { translate } from "../../messages";
import { Card, ErrorText, useAction } from "../../ui";
import { SecretField } from "../publishing/PublishingPage";

interface RecordingSettings {
  enabled: boolean;
  host: string;
  port: number;
  /** Only sent when changed: undefined keeps the stored password, "" clears it. */
  password?: string;
  passwordSet: boolean;
  coverSeconds: number;
  stopDelaySeconds: number;
  fps: number;
}

interface Video {
  baseWidth: number;
  baseHeight: number;
  outputWidth: number;
  outputHeight: number;
  fps: number;
}

type RecordingStage = "idle" | "cover" | "ready" | "live" | "stopping";

export interface RecordingStatus {
  enabled: boolean;
  connected: boolean;
  error?: string;
  warning?: string;
  obsVersion?: string;
  webSocketVersion?: string;
  recording: boolean;
  paused: boolean;
  recordDirectory?: string;
  video?: Video;
  suggestedVideo: Video;
  canvasMatches: boolean;
  outputsActive: boolean;
  stage: RecordingStage;
  match?: { key: string; label: string; play: number };
  lastFile?: string;
  pageAddress?: string;
}

interface RecordingFile {
  matchKey: string;
  play: number;
  label: string;
  path: string;
  stoppedAt: number;
}

const stageLabels: Record<RecordingStage, string> = {
  idle: "待命",
  cover: "錄封面",
  ready: "封面已錄，等待開賽",
  live: "錄影中",
  stopping: "公布後續錄",
};

const statusPollMs = 2000;

/** Polls OBS's status; a zero delay means the caller has no use for it. */
export function useRecordingStatus(delayMs: number) {
  const [status, setStatus] = useState<RecordingStatus | null>(null);
  useEffect(() => {
    if (delayMs <= 0) return undefined;
    let active = true;
    let timer: number | undefined;
    async function poll() {
      try {
        const next = await apiGet<RecordingStatus>("/api/v1/recording/status");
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

/** ok, warn or bad for a status dot or badge; null while recording is off. */
export function recordingHealth(status: RecordingStatus | null): "ok" | "warn" | "bad" | null {
  if (!status?.enabled) return null;
  if (!status.connected || status.error) return "bad";
  return status.warning ? "warn" : "ok";
}

/** A badge on the match page, so a recorder problem shows while matches run. */
export function RecordingBadge() {
  const status = useRecordingStatus(5000);
  const health = recordingHealth(status);
  if (!status || !health) return null;
  const text = !status.connected ? "OBS 未連線" : `錄影：${stageLabels[status.stage]}`;
  return (
    <span
      className={`badge ${health === "bad" ? "danger" : health}`}
      title={translate(status.error || status.warning)}
    >
      {text}
    </span>
  );
}

function sizeText(width: number, height: number) {
  return `${width}×${height}`;
}

function videoText(video: Video) {
  const output =
    video.outputWidth === video.baseWidth && video.outputHeight === video.baseHeight
      ? ""
      : `，輸出 ${sizeText(video.outputWidth, video.outputHeight)}`;
  return `畫布 ${sizeText(video.baseWidth, video.baseHeight)}${output}，${Number(video.fps.toFixed(2))} FPS`;
}

/** The 自動化 tab: OBS records each match, with a cover at the start. */
export function AutomationPanel() {
  const [settings, setSettings] = useState<RecordingSettings | null>(null);
  const [message, setMessage] = useState("");
  const [files, setFiles] = useState<RecordingFile[]>([]);
  const status = useRecordingStatus(statusPollMs);
  const { error, busy, run } = useAction();
  const canvasAction = useAction();

  const loadFiles = useCallback(() => {
    apiGet<{ files: RecordingFile[] }>("/api/v1/recording/files")
      .then((listing) => setFiles(listing.files))
      .catch(() => undefined);
  }, []);

  useEffect(() => {
    void run(async () => setSettings(await apiGet<RecordingSettings>("/api/v1/recording/settings")));
    loadFiles();
  }, [run, loadFiles]);

  // A new file appears in the list once OBS reports it.
  const lastFile = status?.lastFile;
  useEffect(() => {
    if (lastFile) loadFiles();
  }, [lastFile, loadFiles]);

  if (!settings) {
    return (
      <Card>
        <ErrorText>{error}</ErrorText>
        {!error && "載入中"}
      </Card>
    );
  }
  const change = (fields: Partial<RecordingSettings>) => {
    setMessage("");
    setSettings({ ...settings, ...fields });
  };

  function save(event: FormEvent) {
    event.preventDefault();
    setMessage("");
    void run(async () => {
      setSettings(await apiSend<RecordingSettings>("PUT", "/api/v1/recording/settings", settings));
      setMessage(settings?.enabled ? "已儲存，正在連線 OBS" : "已儲存");
    });
  }

  return (
    <div className="split-layout">
      <form className="split-main" onSubmit={save}>
        <Card title="OBS 自動錄影">
          <p className="muted">
            開啟 OBS 的「工具 → WebSocket 伺服器設定」，啟用伺服器後把位址、連接埠和密碼填在這裡。需要 OBS 28 以上。
          </p>
          <label className="check">
            <input
              type="checkbox"
              checked={settings.enabled}
              onChange={(event) => change({ enabled: event.target.checked })}
            />
            啟用自動錄影
          </label>
          <Field label="OBS 位址">
            <input value={settings.host} placeholder="127.0.0.1" onChange={(event) => change({ host: event.target.value })} />
          </Field>
          <Field label="連接埠">
            <input
              type="number"
              min="1"
              max="65535"
              value={settings.port}
              onChange={(event) => change({ port: Number(event.target.value) })}
            />
          </Field>
          <SecretField
            label="密碼"
            value={settings.password}
            configured={settings.passwordSet}
            onChange={(password) => change({ password })}
          />
        </Card>
        <Card title="錄影方式">
          <p className="muted">
            載入場次時先錄幾秒封面再暫停，開賽時切到比賽場景繼續錄，所以比賽從第一秒就在影片裡。測試賽不錄影。
          </p>
          <Field label="封面秒數">
            <input
              type="number"
              min="1"
              max="10"
              value={settings.coverSeconds}
              onChange={(event) => change({ coverSeconds: Number(event.target.value) })}
            />
          </Field>
          <Field label="公布後續錄秒數">
            <input
              type="number"
              min="0"
              max="60"
              value={settings.stopDelaySeconds}
              onChange={(event) => change({ stopDelaySeconds: Number(event.target.value) })}
            />
          </Field>
          <Field label="畫布 FPS">
            <select value={settings.fps} onChange={(event) => change({ fps: Number(event.target.value) })}>
              <option value={30}>30</option>
              <option value={60}>60</option>
            </select>
          </Field>
          <p className="muted">公布後多錄幾秒，影片就會收進觀眾螢幕上的公布成績。</p>
        </Card>
        <div className="settings-save">
          <button disabled={busy}>儲存並連線</button>
          <span role="status" className="ok-text">
            {message}
          </span>
          <ErrorText>{error}</ErrorText>
        </div>
      </form>
      <div className="split-side">
        <ConnectionCard status={status} />
        {status?.connected && (
          <Card title="畫布">
            {status.video && <p>目前：{videoText(status.video)}</p>}
            <p>建議：{videoText(status.suggestedVideo)}</p>
            {status.canvasMatches ? (
              <p className="ok-text">畫布符合 FMS 顯示器的大小。</p>
            ) : (
              <>
                <p className="muted">
                  FMS 的封面和疊加層都是 1920×1080。套用後，OBS 裡原有的場景不會跟著縮放，位置可能要重新調整。
                </p>
                <button
                  className="secondary"
                  disabled={canvasAction.busy || status.outputsActive}
                  onClick={() => void canvasAction.run(() => apiSend("POST", "/api/v1/recording/canvas"))}
                >
                  套用建議畫布
                </button>
                {status.outputsActive && <p className="muted">OBS 正在直播、錄影或使用虛擬攝影機，停止後才能修改。</p>}
              </>
            )}
            <ErrorText>{canvasAction.error}</ErrorText>
          </Card>
        )}
        <Card title="OBS 場景">
          <p>連線後 FMS 會在 OBS 建立兩個場景：</p>
          <dl className="system-facts">
            <dt>RallyPilot Cover</dt>
            <dd>片頭封面：Logo、活動名稱和場次。</dd>
            <dt>RallyPilot Match</dt>
            <dd>比賽畫面，內含觀眾螢幕的疊加層（RallyPilot Overlay，透明背景）。</dd>
          </dl>
          <p className="muted">請把攝影機加進 RallyPilot Match 場景，並拉到 RallyPilot Overlay 下面，分數列才會蓋在畫面上。</p>
        </Card>
        <Card title="最近錄影">
          {files.length === 0 ? (
            <p className="muted">還沒有錄影。</p>
          ) : (
            <ul className="recording-files">
              {files.map((file) => (
                <li key={`${file.path}-${file.stoppedAt}`}>
                  <strong>{file.label || file.matchKey}</strong>
                  {file.play > 1 && <span className="muted"> 第 {file.play} 次</span>}
                  <span className="muted"> · {new Date(file.stoppedAt).toLocaleTimeString()}</span>
                  <code>{file.path}</code>
                </li>
              ))}
            </ul>
          )}
        </Card>
      </div>
    </div>
  );
}

function ConnectionCard({ status }: { status: RecordingStatus | null }) {
  const reconnect = useAction();
  let badge: ReactNode;
  if (!status) badge = <span className="badge">讀取中</span>;
  else if (!status.enabled) badge = <span className="badge">未啟用</span>;
  else if (status.connected) badge = <span className="badge ok">已連線</span>;
  else badge = <span className="badge danger">未連線</span>;
  return (
    <Card title="OBS 狀態">
      <p className="badges">
        {badge}
        {status?.connected && (
          <span className={status.recording ? "badge warn" : "badge"}>
            {status.recording ? (status.paused ? "錄影暫停" : "錄影中") : "未錄影"}
          </span>
        )}
      </p>
      <ErrorText>{translate(status?.error)}</ErrorText>
      {status?.warning && <p className="warning">{translate(status.warning)}</p>}
      {status?.connected && (
        <dl className="system-facts">
          <dt>OBS 版本</dt>
          <dd>
            {status.obsVersion}（WebSocket {status.webSocketVersion}）
          </dd>
          <dt>自動錄影</dt>
          <dd>
            {stageLabels[status.stage]}
            {status.match && ` · ${status.match.label || status.match.key}`}
          </dd>
          <dt>錄影資料夾</dt>
          <dd>{status.recordDirectory || "—"}</dd>
          <dt>頁面位址</dt>
          <dd>{status.pageAddress}</dd>
        </dl>
      )}
      {status?.enabled && (
        <button
          className="secondary"
          disabled={reconnect.busy}
          onClick={() => void reconnect.run(() => apiSend("POST", "/api/v1/recording/reconnect"))}
        >
          重新連線
        </button>
      )}
      <ErrorText>{reconnect.error}</ErrorText>
    </Card>
  );
}

/** A label beside its input, the way settings forms read down a column. */
function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="settings-field">
      <span>{label}</span>
      {children}
    </label>
  );
}
