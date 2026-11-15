import { useCallback, useEffect, useState, type FormEvent } from "react";
import { apiGet, apiSend } from "../../api";
import type { ManagedDisplay } from "../../displays/ManagedScreen";
import { Card, ErrorText, useAction } from "../../ui";
import { AudienceRulesPanel } from "./AudienceRules";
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
const defaultSponsorSeconds = "10";
/** Screens composited over video default to a green background; the rest default to dark. */
const keyedTypes = ["audience", "wall", "lower_third"];
const stationNames = ["R1", "R2", "R3", "B1", "B2", "B3"];

const typeLabels: Record<string, string> = {
  audience: "觀眾螢幕",
  wall: "場邊輔助螢幕",
  announcer: "播報員",
  queueing: "排隊",
  rankings: "排名",
  bracket: "聯盟賽對戰表",
  field_monitor: "場地監控（FTA）",
  station: "站位螢幕",
  lower_third: "下方字幕",
  sponsors: "贊助商輪播",
};

type ParameterName = "background" | "reversed" | "sound" | "preview" | "station" | "seconds";

/** The parameters each screen reads; the row shows only these. */
const typeParameters: Record<string, ParameterName[]> = {
  audience: ["reversed", "background", "sound", "preview"],
  wall: ["reversed", "background"],
  announcer: [],
  queueing: ["background"],
  rankings: ["background"],
  bracket: ["background"],
  field_monitor: ["background"],
  station: ["station", "background"],
  lower_third: ["background"],
  sponsors: ["seconds", "background"],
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

/** Keeps only the parameters the chosen screen reads, so a type change leaves nothing stale behind. */
function paramsForType(type: string, params: Record<string, string>): Record<string, string> {
  const kept: Record<string, string> = {};
  for (const name of typeParameters[type] ?? []) {
    if (params[name] !== undefined) kept[name] = params[name];
  }
  return kept;
}

/** Every screen in one table: what it shows, its parameters, and a save per row. */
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
  const onlineCount = listing.displays.filter((display) =>
    allConnections.some((connection) => connection.id === display.id && connection.online),
  ).length;

  return (
    <div className="display-supervision">
      <div className="page-toolbar">
        <p className="muted">
          每台螢幕各自儲存，儲存後只有那台會套用新設定。瀏覽器或裝置當機時無法從這裡修復，請到裝置上重新開啟。
        </p>
        <button
          className="secondary"
          disabled={busy || listing.displays.length === 0}
          onClick={() =>
            act(() =>
              Promise.all(
                listing.displays.map((display) => apiSend("POST", `/api/v1/displays/${display.id}/reload`)),
              ),
            )
          }
        >
          全部重新整理
        </button>
      </div>
      <ErrorText>{error}</ErrorText>

      {waiting.length > 0 && (
        <Card title="等待指派">
          <p className="muted">這些螢幕已連線但還沒有名稱。核對螢幕上顯示的配對碼後指派。</p>
          {waiting.map((connection) => (
            <div className="connection-row" key={connection.token}>
              <strong className="pairing-code">{connection.code || "暫時顯示器"}</strong>
              <span className="muted">
                {connection.ip} · {connection.width} × {connection.height}
              </span>
              <NewDisplayForm
                busy={busy}
                initial={{ ...connection.config, id: connection.id, label: "" }}
                submitLabel={connection.config.type ? "收編" : "指派"}
                onSave={(display) =>
                  act(() => apiSend("POST", "/api/v1/displays/assign", { token: connection.token, display }))
                }
              />
            </div>
          ))}
        </Card>
      )}

      <section className="card display-table-card">
        <div className="display-table-head">
          <h2>顯示器</h2>
          <span className="muted">
            {onlineCount} 台在線 · {listing.displays.length - onlineCount} 台離線
          </span>
        </div>
        <div className="table-wrap">
          <table className="display-table">
            <thead>
              <tr>
                <th>名稱</th>
                <th>狀態</th>
                <th>畫面</th>
                <th>參數（依畫面而定）</th>
                <th aria-label="操作" />
              </tr>
            </thead>
            <tbody>
              {listing.displays.length === 0 && (
                <tr>
                  <td colSpan={5} className="muted">
                    尚無顯示器。在螢幕裝置開啟 /display，再到上方指派，或在下方新增。
                  </td>
                </tr>
              )}
              {listing.displays.map((display) => (
                <DisplayRow
                  key={display.id}
                  display={display}
                  connections={allConnections.filter((connection) => connection.id === display.id)}
                  busy={busy}
                  act={act}
                />
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <div className="display-bottom">
        <Card title="新增顯示器">
          <NewDisplayForm busy={busy} onSave={(display) => act(() => apiSend("POST", "/api/v1/displays", display))} />
        </Card>
        <AudienceRulesPanel />
      </div>
    </div>
  );
}

function DisplayRow({
  display,
  connections,
  busy,
  act,
}: {
  display: ManagedDisplay;
  connections: Connection[];
  busy: boolean;
  act: (operation: () => Promise<unknown>) => Promise<void>;
}) {
  const [draft, setDraft] = useState<ManagedDisplay>(display);
  const [savedAt, setSavedAt] = useState(0);
  const savedVersion = JSON.stringify(display);
  // A change saved from elsewhere replaces the row, unless this row has unsaved edits.
  const [baseline, setBaseline] = useState(savedVersion);
  const dirty = JSON.stringify(draft) !== baseline;
  useEffect(() => {
    if (!dirty) {
      setDraft(display);
      setBaseline(savedVersion);
    }
    // Only a new saved version matters here; dirty is read at that moment.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [savedVersion]);

  const online = connections.filter((connection) => connection.online);
  const offline = connections.find((connection) => !connection.online);
  const justSaved = Date.now() - savedAt < 4000 && !dirty;

  function save(event: FormEvent) {
    event.preventDefault();
    const next = { ...draft, params: paramsForType(draft.type, draft.params) };
    void act(async () => {
      await apiSend("PUT", `/api/v1/displays/${display.id}`, next);
      setBaseline(JSON.stringify(next));
      setDraft(next);
      setSavedAt(Date.now());
    });
  }

  return (
    <tr className={dirty ? "dirty" : undefined}>
      <td>
        <input
          className="display-label"
          aria-label={`${display.id} 的標籤`}
          maxLength={100}
          value={draft.label}
          placeholder={display.id}
          onChange={(event) => setDraft({ ...draft, label: event.target.value })}
        />
        <code className="display-address" title="這台螢幕的網址">
          {displayAddress(display)}
        </code>
      </td>
      <td>
        <span className={online.length > 0 ? "badge ok" : "badge danger"}>
          {online.length > 0
            ? "在線"
            : offline
              ? `離線 ${Math.floor(secondsSince(offline.lastSeen) / 60)} 分`
              : "從未連線"}
        </span>
        {online.length > 1 && <span className="badge warn">重複連線 {online.length}</span>}
      </td>
      <td>
        <select
          aria-label={`${display.id} 的畫面`}
          value={draft.type}
          onChange={(event) => setDraft({ ...draft, type: event.target.value })}
        >
          {Object.entries(typeLabels).map(([type, label]) => (
            <option key={type} value={type}>
              {label}
            </option>
          ))}
        </select>
      </td>
      <td>
        <ParameterControls
          display={draft}
          onChange={(name, value) => setDraft({ ...draft, params: { ...draft.params, [name]: value } })}
        />
      </td>
      <td className="row-actions">
        <form onSubmit={save}>
          {dirty ? (
            <>
              <button className="small" disabled={busy}>
                儲存
              </button>
              <button
                type="button"
                className="secondary small"
                onClick={() => setDraft(JSON.parse(baseline) as ManagedDisplay)}
              >
                還原
              </button>
            </>
          ) : justSaved ? (
            <span className="badge ok">已儲存並套用到螢幕</span>
          ) : (
            <>
              <button
                type="button"
                className="secondary small"
                disabled={busy || online.length === 0}
                onClick={() => act(() => apiSend("POST", `/api/v1/displays/${display.id}/identify`))}
              >
                辨識
              </button>
              <button
                type="button"
                className="secondary small"
                disabled={busy}
                onClick={() => act(() => apiSend("POST", `/api/v1/displays/${display.id}/reload`))}
              >
                重新整理
              </button>
              <button
                type="button"
                className="secondary small"
                disabled={busy}
                onClick={() => {
                  if (window.confirm(`確定要移除顯示器 ${display.label || display.id}？`)) {
                    void act(() => apiSend("DELETE", `/api/v1/displays/${display.id}`));
                  }
                }}
              >
                移除
              </button>
            </>
          )}
        </form>
      </td>
    </tr>
  );
}

function ParameterControls({
  display,
  onChange,
}: {
  display: ManagedDisplay;
  onChange: (name: ParameterName, value: string) => void;
}) {
  const names = typeParameters[display.type] ?? [];
  if (names.length === 0) return <span className="muted">這個畫面沒有參數</span>;
  const defaultColor = keyedTypes.includes(display.type) ? defaultKeyedColor : defaultDarkColor;
  return (
    <div className="display-params">
      {names.map((name) => {
        switch (name) {
          case "reversed":
            return (
              <label key={name}>
                方向
                <select value={display.params.reversed === "1" ? "1" : "0"} onChange={(event) => onChange(name, event.target.value)}>
                  <option value="0">跟隨場地</option>
                  <option value="1">翻轉</option>
                </select>
              </label>
            );
          case "background":
            return (
              <label key={name}>
                背景
                <input
                  type="color"
                  value={`#${display.params.background || defaultColor}`}
                  onChange={(event) => onChange(name, event.target.value.slice(1))}
                />
              </label>
            );
          case "sound":
            return (
              <label key={name}>
                音效
                <select value={display.params.sound === "1" ? "1" : "0"} onChange={(event) => onChange(name, event.target.value)}>
                  <option value="1">開</option>
                  <option value="0">關</option>
                </select>
              </label>
            );
          case "preview":
            return (
              <label key={name}>
                賽前介紹
                <select value={display.params.preview === "half" ? "half" : "full"} onChange={(event) => onChange(name, event.target.value)}>
                  <option value="full">整頁</option>
                  <option value="half">半頁（只佔下半部）</option>
                </select>
              </label>
            );
          case "station":
            return (
              <label key={name}>
                站位
                <select value={display.params.station || stationNames[0]} onChange={(event) => onChange(name, event.target.value)}>
                  {stationNames.map((station) => (
                    <option key={station}>{station}</option>
                  ))}
                </select>
              </label>
            );
          case "seconds":
            return (
              <label key={name}>
                輪播秒數
                <input
                  type="number"
                  min={1}
                  max={3600}
                  value={display.params.seconds || defaultSponsorSeconds}
                  onChange={(event) => onChange(name, event.target.value)}
                />
              </label>
            );
        }
      })}
    </div>
  );
}

function NewDisplayForm({
  initial,
  busy,
  onSave,
  submitLabel = "新增",
}: {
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

  function submit(event: FormEvent) {
    event.preventDefault();
    onSave({ ...display, params: paramsForType(display.type, display.params) });
  }

  return (
    <form className="display-editor" onSubmit={submit}>
      <label>
        名稱（英文小寫）
        <input
          required
          pattern="[a-z][a-z0-9\-]{0,47}"
          placeholder="pit-1"
          value={display.id}
          disabled={Boolean(initial?.id)}
          onChange={(event) => setDisplay({ ...display, id: event.target.value })}
        />
      </label>
      <label>
        標籤
        <input maxLength={100} value={display.label} onChange={(event) => setDisplay({ ...display, label: event.target.value })} />
      </label>
      <label>
        畫面
        <select value={display.type} onChange={(event) => setDisplay({ ...display, type: event.target.value })}>
          {Object.entries(typeLabels).map(([type, label]) => (
            <option key={type} value={type}>
              {label}
            </option>
          ))}
        </select>
      </label>
      <ParameterControls
        display={display}
        onChange={(name, value) => setDisplay({ ...display, params: { ...display.params, [name]: value } })}
      />
      <button disabled={busy}>{submitLabel}</button>
    </form>
  );
}
