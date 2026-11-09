import { useCallback, useEffect, useState, type FormEvent } from "react";
import { apiGet, apiSend } from "../../api";
import type { ManagedDisplay } from "../../displays/ManagedScreen";
import { Link } from "../../router";
import { Card, ErrorText, useAction } from "../../ui";
import "./supervision.css";

interface Connection {
  token: string;
  id: string;
  code: string;
  ip: string;
  width: number;
  height: number;
  online: boolean;
  lastSeen: string;
  config: ManagedDisplay;
}

interface DisplayListing {
  displays: ManagedDisplay[];
  groups: Record<string, Connection[]>;
}

const refreshMs = 3000;
const millisecondsPerSecond = 1000;
const defaultKeyedColor = "00ff00";
const defaultDarkColor = "101827";
const keyedTypes = ["audience", "wall", "lower_third"];
const stationNames = ["R1", "R2", "R3", "B1", "B2", "B3"];

const typeLabels: Record<string, string> = {
  audience: "觀眾",
  wall: "Wall 輔助螢幕",
  announcer: "播報員",
  queueing: "排隊",
  rankings: "排名",
  bracket: "賽圖",
  field_monitor: "公開場地監看",
  station: "選手站",
  lower_third: "Lower Third 字幕",
  sponsors: "贊助商輪播",
};

function displayAddress(display: ManagedDisplay): string {
  const query = new URLSearchParams(display.params ?? {});
  query.set("type", display.type);
  query.set("id", display.id);
  return `${location.origin}/display?${query}`;
}

function secondsSince(time: string): number {
  return Math.floor((Date.now() - Date.parse(time)) / millisecondsPerSecond);
}

/** One place to see and change every screen, with no visit to the device. */
export function Supervision() {
  const [listing, setListing] = useState<DisplayListing>({ displays: [], groups: {} });
  const { error, busy, run } = useAction();

  const refresh = useCallback(() => {
    apiGet<DisplayListing>("/api/v1/displays").then(setListing).catch(() => undefined);
  }, []);

  useEffect(() => {
    refresh();
    const timer = window.setInterval(refresh, refreshMs);
    return () => window.clearInterval(timer);
  }, [refresh]);

  const act = (operation: () => Promise<unknown>) =>
    run(async () => {
      await operation();
      refresh();
    });
  const allConnections = Object.values(listing.groups).flat();
  // Assigned browsers appear under their display; these still need a decision.
  const waiting = allConnections.filter((connection) => connection.online && (!connection.id || !connection.config.type));

  return (
    <div className="display-supervision">
      <Card title="顯示器">
        <p>
          每個畫面用你取的名稱識別，設定存在活動資料庫。瀏覽器或裝置當機時無法從這裡修復，請到裝置上重新開啟。
        </p>
        <p>
          <Link href="/match/play?tab=screens">切換觀眾畫面內容</Link>
        </p>
        <ErrorText>{error}</ErrorText>
      </Card>

      <Card title="新增顯示器">
        <DisplayEditor busy={busy} onSave={(display) => act(() => apiSend("POST", "/api/v1/displays", display))} />
      </Card>

      {waiting.length > 0 && (
        <Card title="等待指派">
          {waiting.map((connection) => (
            <div className="connection-row" key={connection.token}>
              <strong className="pairing-code">{connection.code || "暫時顯示器"}</strong>
              <span>{connection.ip} · {connection.width} × {connection.height}</span>
              <DisplayEditor
                busy={busy}
                initial={{ ...connection.config, id: connection.id, label: "" }}
                submitLabel={connection.config.type ? "收編" : "指派"}
                onSave={(display) => act(() => apiSend("POST", "/api/v1/displays/assign", {
                  token: connection.token, display,
                }))}
              />
            </div>
          ))}
        </Card>
      )}

      {listing.displays.map((display) => {
        const connections = allConnections.filter((connection) => connection.id === display.id);
        const online = connections.filter((connection) => connection.online);
        const offline = connections.find((connection) => !connection.online);
        return (
          <Card key={display.id} title={display.label || display.id}>
            <p>
              <span className={online.length > 0 ? "badge ok" : "badge danger"}>
                {online.length > 0
                  ? `上線 ${online.length} 個連線`
                  : offline ? `離線 ${secondsSince(offline.lastSeen)} 秒` : "從未連線"}
              </span>
              {online.length > 1 && <span className="badge warn">鏡像或重複連線</span>}
              {online.map((connection) => (
                <span key={connection.token} className="muted"> {connection.ip} · {connection.width} × {connection.height}</span>
              ))}
            </p>
            <DisplayEditor
              key={JSON.stringify(display)}
              busy={busy}
              initial={display}
              onSave={(next) => act(() => apiSend("PUT", `/api/v1/displays/${display.id}`, next))}
            />
            {/* Field networks are plain HTTP, where browsers offer no clipboard to copy with. */}
            <code className="display-address">{displayAddress(display)}</code>
            <div className="actions">
              <button className="secondary" disabled={busy}
                onClick={() => act(() => apiSend("POST", `/api/v1/displays/${display.id}/reload`))}>重新載入</button>
              <button className="secondary" disabled={busy}
                onClick={() => act(() => apiSend("POST", `/api/v1/displays/${display.id}/identify`))}>顯示名稱 10 秒</button>
              <button className="secondary" disabled={busy}
                onClick={() => {
                  if (window.confirm(`確定要刪除顯示器 ${display.id}？`)) {
                    void act(() => apiSend("DELETE", `/api/v1/displays/${display.id}`));
                  }
                }}>刪除</button>
            </div>
          </Card>
        );
      })}
    </div>
  );
}

function DisplayEditor({ initial, busy, onSave, submitLabel = "儲存" }: {
  initial?: ManagedDisplay;
  busy: boolean;
  onSave: (display: ManagedDisplay) => void;
  submitLabel?: string;
}) {
  const [display, setDisplay] = useState<ManagedDisplay>(() => ({
    id: initial?.id ?? "",
    label: initial?.label ?? "",
    type: initial?.type || "audience",
    params: initial?.params ?? {},
  }));
  const setParam = (name: string, value: string) =>
    setDisplay({ ...display, params: { ...display.params, [name]: value } });
  const defaultColor = keyedTypes.includes(display.type) ? defaultKeyedColor : defaultDarkColor;

  function submit(event: FormEvent) {
    event.preventDefault();
    onSave(display);
  }

  return (
    <form className="display-editor" onSubmit={submit}>
      <label>
        名稱（英文小寫）
        <input required pattern="[a-z][a-z0-9\-]{0,47}" placeholder="pit-1" value={display.id}
          disabled={Boolean(initial?.id)} onChange={(event) => setDisplay({ ...display, id: event.target.value })} />
      </label>
      <label>
        標籤
        <input maxLength={100} value={display.label} onChange={(event) => setDisplay({ ...display, label: event.target.value })} />
      </label>
      <label>
        畫面
        <select value={display.type} onChange={(event) => setDisplay({ ...display, type: event.target.value })}>
          {Object.entries(typeLabels).map(([type, label]) => <option key={type} value={type}>{label}</option>)}
        </select>
      </label>
      <label>
        背景顏色
        <input type="color" value={`#${display.params.background || defaultColor}`}
          onChange={(event) => setParam("background", event.target.value.slice(1))} />
      </label>
      <label className="check">
        <input type="checkbox" checked={display.params.reversed === "1"}
          onChange={(event) => setParam("reversed", event.target.checked ? "1" : "0")} />
        交換紅藍左右
      </label>
      {display.type === "audience" && (
        <label className="check">
          <input type="checkbox" checked={display.params.sound === "1"}
            onChange={(event) => setParam("sound", event.target.checked ? "1" : "0")} />
          播放音效
        </label>
      )}
      {display.type === "station" && (
        <label>
          站位
          <select value={display.params.station || stationNames[0]} onChange={(event) => setParam("station", event.target.value)}>
            {stationNames.map((station) => <option key={station}>{station}</option>)}
          </select>
        </label>
      )}
      {display.type === "sponsors" && (
        <label>
          輪播秒數
          <input type="number" min={1} max={3600} value={display.params.seconds || 10}
            onChange={(event) => setParam("seconds", event.target.value)} />
        </label>
      )}
      <button disabled={busy}>{submitLabel}</button>
    </form>
  );
}
