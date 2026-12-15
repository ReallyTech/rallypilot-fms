import { useCallback, useEffect, useState } from "react";
import { apiGet, apiSend, fieldCommand, testDevice, type User } from "../../api";
import { translate } from "../../messages";
import { Link } from "../../router";
import { Card, ErrorText, can, useAction } from "../../ui";
import "./status.css";

export type ServiceLevel = "ok" | "warn" | "bad" | "off";
type ServiceGroup = "field" | "upload" | "automation";

export interface ServiceStatus {
  id: string;
  group: ServiceGroup;
  level: ServiceLevel;
  /** A short code this page words. */
  state: string;
  /** The English error, translated for display. */
  detail?: string;
  count?: number;
  lastSuccessMs?: number;
  /** When a failed upload is tried again. */
  nextAttemptMs?: number;
  actions?: string[];
}

/** One service moving to a new state, newest first in the status reply. */
export interface ServiceChange {
  atMs: number;
  id: string;
  level: ServiceLevel;
  state: string;
  detail?: string;
  count?: number;
}

export const statusPath = "/status";

const serviceNames: Record<string, string> = {
  ds: "DS 服務",
  network: "場地網路",
  plc: "PLC",
  stations: "站位節點",
  teamsigns: "站位看板",
  scoreboard: "Scoreboard",
  tba: "TBA",
  obs: "OBS 錄影",
  nexus: "Nexus",
};

const groupNames: Record<ServiceGroup, string> = { field: "場地", upload: "上傳", automation: "自動化" };

const stateNames: Record<string, string> = {
  off: "未使用",
  ok: "正常",
  not_ready: "未就緒",
  warning: "有警告",
  error: "錯誤",
  configuring: "設定中",
  disconnected: "未連線",
  unhealthy: "異常",
  stopped: "已停止重試",
  retrying: "重試中",
  pending: "等待上傳",
  fetch_error: "讀取失敗",
  auto_queue_failed: "AutoQueue 失敗",
  lineup_error: "名單無法套用",
  // OBS recording stages.
  idle: "待命",
  cover: "錄封面",
  ready: "封面已錄",
  live: "錄影中",
  stopping: "公布後續錄",
};

export function serviceName(service: ServiceStatus): string {
  return serviceNames[service.id] ?? service.id;
}

export function serviceStateText(service: ServiceStatus): string {
  if ((service.id === "stations" || service.id === "teamsigns") && service.state === "ok") return `${service.count ?? 0} 台在線`;
  if (service.state === "offline") return `${service.count ?? 0} 台離線`;
  const text = stateNames[service.state] ?? service.state;
  if (service.group === "upload") return [text, ...uploadLag(service)].join("・");
  return text;
}

/** How far an upload is behind and when it tries again, so the crew knows whether to wait. */
function uploadLag(service: ServiceStatus): string[] {
  const parts: string[] = [];
  if (service.count && service.state !== "ok") parts.push(`落後 ${service.count} 場`);
  if (service.nextAttemptMs && service.state === "retrying") {
    const seconds = Math.max(0, Math.round((service.nextAttemptMs - Date.now()) / 1000));
    parts.push(seconds > 0 ? `${seconds} 秒後重試` : "正在重試");
  }
  return parts;
}

const statusPollMs = 3000;

/** Polls every service's status; a zero delay means the caller has no use for it. */
export function useServiceStatus(delayMs: number) {
  const [services, setServices] = useState<ServiceStatus[] | null>(null);
  const [history, setHistory] = useState<ServiceChange[]>([]);
  const [tick, setTick] = useState(0);
  useEffect(() => {
    if (delayMs <= 0) return undefined;
    let active = true;
    let timer: number | undefined;
    async function poll() {
      try {
        const reply = await apiGet<{ services: ServiceStatus[]; history?: ServiceChange[] }>("/api/v1/services/status");
        if (active) {
          setServices(reply.services);
          setHistory(reply.history ?? []);
        }
      } catch {
        if (active) setServices(null);
      } finally {
        if (active) timer = window.setTimeout(poll, delayMs);
      }
    }
    void poll();
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, [delayMs, tick]);
  // Polls again straight away, after a retry button.
  const refresh = useCallback(() => setTick((value) => value + 1), []);
  return { services, history, refresh };
}

/** Who sees the strip and the page, and may press their retry buttons. */
export function watchesServices(user: User | null): boolean {
  return can(user, "fta", "scorekeeper");
}

/** One chip per service in use, healthy ones included, each opening the status page. */
export function ServiceStrip() {
  const { services } = useServiceStatus(statusPollMs);
  if (!services) return null;
  const shown = services.filter((service) => service.level !== "off");
  if (shown.length === 0) return null;
  return (
    <nav className="service-strip" aria-label="服務狀態">
      {shown.map((service) => (
        <Link
          key={service.id}
          href={statusPath}
          className={`service-chip ${service.level}`}
          title={translate(service.detail) || undefined}
        >
          <i aria-hidden />
          <b>{serviceName(service)}</b>
          <span>{serviceStateText(service)}</span>
        </Link>
      ))}
    </nav>
  );
}

function timeText(ms?: number) {
  return ms ? new Date(ms).toLocaleTimeString() : "";
}

/** The retry buttons a service offers; none changes a setting. */
function ServiceActions({ service, onDone }: { service: ServiceStatus; onDone: () => void }) {
  const { error, busy, run } = useAction();
  const [message, setMessage] = useState("");
  const act = (label: string, action: () => Promise<unknown>) =>
    void run(async () => {
      setMessage("");
      await action();
      setMessage(`${label}：已送出`);
      onDone();
    });
  const buttons: { label: string; onClick: () => void }[] = [];
  for (const action of service.actions ?? []) {
    if (action === "reset_network") {
      buttons.push({ label: "重設網路", onClick: () => act("重設網路", () => fieldCommand({ command: "reset_network" })) });
    } else if (action === "test" && service.id === "network") {
      buttons.push({ label: "測試基地台", onClick: () => act("測試基地台", () => testDevice("access_point")) });
      buttons.push({ label: "測試路由器", onClick: () => act("測試路由器", () => testDevice("router")) });
    } else if (action === "test" && service.id === "plc") {
      buttons.push({ label: "測試 PLC", onClick: () => act("測試 PLC", () => testDevice("plc")) });
    } else if (action === "resend") {
      buttons.push({
        label: "全部重新上傳",
        onClick: () => act("全部重新上傳", () => apiSend("POST", "/api/v1/publishing/resend", { target: service.id })),
      });
    } else if (action === "reconnect") {
      buttons.push({ label: "重新連線", onClick: () => act("重新連線", () => apiSend("POST", "/api/v1/recording/reconnect")) });
    } else if (action === "refresh") {
      buttons.push({ label: "立即讀取", onClick: () => act("立即讀取", () => apiSend("POST", "/api/v1/nexus/refresh")) });
    }
  }
  if (buttons.length === 0) return null;
  return (
    <div className="service-actions">
      {buttons.map((button) => (
        <button key={button.label} className="secondary small" disabled={busy} onClick={button.onClick}>
          {button.label}
        </button>
      ))}
      <span role="status" className="ok-text">
        {message}
      </span>
      <ErrorText>{error}</ErrorText>
    </div>
  );
}

/** Where an administrator changes each service's settings. */
const settingsTabs: Record<ServiceGroup, string> = { field: "network", upload: "upload", automation: "automation" };

/** Every service in one place, so the field crew can see and retry without settings access. */
export function ServiceStatusPage({ user }: { user: User | null }) {
  const { services, history, refresh } = useServiceStatus(statusPollMs);
  if (!services) {
    return <Card>讀取中</Card>;
  }
  const groups: ServiceGroup[] = ["field", "upload", "automation"];
  return (
    <div className="service-page">
      {groups.map((group) => (
        <Card
          key={group}
          title={
            <>
              {groupNames[group]}
              {can(user, "admin") && (
                <Link className="service-settings" href={`/settings?tab=${settingsTabs[group]}`}>
                  設定
                </Link>
              )}
            </>
          }
        >
          <ul className="service-list">
            {services
              .filter((service) => service.group === group)
              .map((service) => (
                <li key={service.id} className={`service-row ${service.level}`}>
                  <div className="service-head">
                    <span className={`service-chip ${service.level}`}>
                      <i aria-hidden />
                      <b>{serviceName(service)}</b>
                      <span>{serviceStateText(service)}</span>
                    </span>
                    {service.lastSuccessMs ? (
                      <span className="muted">最後成功 {timeText(service.lastSuccessMs)}</span>
                    ) : null}
                  </div>
                  {service.detail && (
                    <p className={service.level === "bad" ? "error" : "muted"}>{translate(service.detail)}</p>
                  )}
                  {service.level !== "off" && <ServiceActions service={service} onDone={refresh} />}
                </li>
              ))}
          </ul>
        </Card>
      ))}
      <ServiceHistory changes={history} />
    </div>
  );
}

/** Recent state changes, so the crew can see when something broke and when it came back. */
function ServiceHistory({ changes }: { changes: ServiceChange[] }) {
  return (
    <Card title="最近變化">
      {changes.length === 0 ? (
        <p className="muted">開啟以來沒有服務改變狀態。</p>
      ) : (
        <ul className="service-history">
          {changes.map((change) => {
            const service: ServiceStatus = { ...change, group: "field" };
            const detail = translate(change.detail);
            return (
              <li key={`${change.atMs}-${change.id}`}>
                <span className="muted">{timeText(change.atMs)}</span>
                <span className={`service-chip ${change.level}`}>
                  <i aria-hidden />
                  <b>{serviceName(service)}</b>
                  <span>{serviceStateText(service)}</span>
                </span>
                {detail && <span className={change.level === "bad" ? "error" : "muted"}>{detail}</span>}
              </li>
            );
          })}
        </ul>
      )}
    </Card>
  );
}
