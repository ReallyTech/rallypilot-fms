import { useCallback, useEffect, useState } from "react";
import { apiGet, apiSend, getDevices, saveDevices, type ButtonSource, type User } from "../../api";
import { useField } from "../../field";
import { StationNodesPanel } from "../devices/StationNodesPanel";
import { askConfirm, Card, ErrorText, can, stationNames, useAction } from "../../ui";
import "./teamsigns.css";

interface Hello {
  deviceId: string;
  hostname: string;
  version: string;
  ip: string;
  outputs?: string[];
  capabilities?: string[];
}

/** What a sign's agent reports every two seconds; every field may be missing. */
interface SignStatus {
  station?: string | null;
  forceScreen?: string | null;
  fms?: { stream?: boolean; watch?: boolean };
  screens?: { connected?: number };
  /**
   * inputsUnpowered: all five inputs read as on, which happens when their pull-up
   * supply is off. no12v is its older name, which early agents send instead.
   */
  board?: { connected?: boolean; inputsUnpowered?: boolean; no12v?: boolean };
  buttons?: { connected?: boolean; eStopPressed?: boolean; aStopPressed?: boolean };
  brightness?: number;
  /** Only from a sign with the "sound" capability; volume is 0 to 100. */
  sound?: { enabled?: boolean; volume?: number };
  displayPower?: Record<string, boolean>;
  system?: { tempC?: { cpu?: number } };
}

interface Sign {
  id: string;
  name: string;
  station: string;
  deviceId: string;
  online: boolean;
  ip?: string;
  lastSeenAt?: number;
  hello?: Hello;
  status?: SignStatus;
  fresh: boolean;
  eStopStuck: boolean;
}

interface Pending {
  code: string;
  ip: string;
  connectedAt: number;
  hello?: Hello;
}

interface Listing {
  signs: Sign[];
  pending: Pending[];
}

/** Screens a sign can be held on; empty follows FMS. */
const forcedScreens = [
  { value: "", label: "跟隨 FMS" },
  { value: "standby", label: "待機" },
  { value: "blank", label: "全黑" },
  { value: "logo", label: "Logo" },
  { value: "field_reset", label: "場地重設" },
  { value: "volunteers", label: "志工入場" },
  { value: "break", label: "休息倒數" },
];

/** The match sounds a sign can play on request, as the audience display names them. */
const testSounds = [
  { value: "auto", label: "自動開始" },
  { value: "teleop", label: "手動開始" },
  { value: "endgame", label: "終局" },
  { value: "matchEnd", label: "比賽結束" },
  { value: "abort", label: "比賽中止" },
];

const pollMs = 2000;
const sourcePollMs = 5000;
const identifySeconds = 10;

function timeText(ms?: number) {
  return ms ? new Date(ms).toLocaleTimeString() : "—";
}

function useListing() {
  const [listing, setListing] = useState<Listing>({ signs: [], pending: [] });
  const [failure, setFailure] = useState("");
  const refresh = useCallback(async () => {
    try {
      setListing(await apiGet<Listing>("/api/v1/teamsigns"));
      setFailure("");
    } catch (error) {
      setFailure(error instanceof Error ? error.message : "無法載入站位看板");
    }
  }, []);
  useEffect(() => {
    void refresh();
    const timer = window.setInterval(() => void refresh(), pollMs);
    return () => window.clearInterval(timer);
  }, [refresh]);
  return { listing, failure, refresh };
}

/** The team signs at the driver stations: pairing, stations, what they show. */
const sourceNames: Record<ButtonSource, string> = { none: "無", node: "站位節點", plc: "PLC", teamsign: "站位看板" };

/**
 * The stop button source of each station, which field network settings declare
 * by station. Only the FTA and administrators may read it.
 */
function useButtonSources(enabled: boolean) {
  const [sources, setSources] = useState<ButtonSource[] | null>(null);
  const refresh = useCallback(async () => {
    if (!enabled) return;
    try {
      setSources((await getDevices()).buttonSources);
    } catch {
      setSources(null);
    }
  }, [enabled]);
  useEffect(() => {
    void refresh();
    const timer = window.setInterval(() => void refresh(), sourcePollMs);
    return () => window.clearInterval(timer);
  }, [refresh]);
  /** Makes the team sign the station's button source, leaving every other setting as it is. */
  const makeTeamsignSource = async (station: string) => {
    const index = stationNames.indexOf(station);
    if (index < 0) return;
    const settings = await getDevices();
    settings.buttonSources[index] = "teamsign";
    await saveDevices(settings);
    await refresh();
  };
  return { sources, makeTeamsignSource };
}

export function TeamSignsPage({ user }: { user: User | null }) {
  const { listing, failure, refresh } = useListing();
  const manage = can(user, "fta");
  const buttonSources = useButtonSources(manage);
  const action = useAction();
  const taken = new Map(listing.signs.filter((sign) => sign.station).map((sign) => [sign.station, sign.name]));

  /** Assigns the signs, in the order listed, to R1 to B3; extra signs are left unassigned. */
  function assignInOrder() {
    void action.run(async () => {
      for (const sign of listing.signs) {
        if (sign.station) await apiSend("PUT", `/api/v1/teamsigns/${sign.id}`, { name: sign.name, station: "" });
      }
      for (const [index, sign] of listing.signs.entries()) {
        await apiSend("PUT", `/api/v1/teamsigns/${sign.id}`, { name: sign.name, station: stationNames[index] ?? "" });
      }
      await refresh();
    });
  }

  function identifyAll() {
    void action.run(async () => {
      for (const sign of listing.signs.filter((candidate) => candidate.online)) {
        await apiSend("POST", `/api/v1/teamsigns/${sign.id}/identify`, { seconds: identifySeconds });
      }
    });
  }

  return (
    <div className="teamsign-page">
      <div className="page-toolbar">
        <p className="muted">
          每台站位看板開機後會連到 FMS：未配對時螢幕顯示 4 碼配對碼，在這裡配對並指派站位。斷線時看板會照最後一次的分派繼續顯示。
        </p>
        <div className="actions">
          {manage && (
            <button className="secondary" disabled={action.busy || listing.signs.length === 0} onClick={assignInOrder}>
              依序分派 R1–B3
            </button>
          )}
          <button
            className="secondary"
            disabled={action.busy || !listing.signs.some((sign) => sign.online)}
            onClick={identifyAll}
          >
            全部辨識
          </button>
        </div>
      </div>
      <ErrorText>{failure || action.error}</ErrorText>
      {listing.pending.length > 0 && (
        <Card title="等待配對">
          <ul className="teamsign-pending">
            {listing.pending.map((pending) => (
              <PendingRow key={pending.code} pending={pending} manage={manage} taken={taken} onDone={refresh} />
            ))}
          </ul>
        </Card>
      )}
      <div className="teamsign-grid">
        {listing.signs.map((sign) => (
          <SignCard
            key={sign.id}
            sign={sign}
            manage={manage}
            taken={taken}
            onDone={refresh}
            source={buttonSources.sources?.[stationNames.indexOf(sign.station)]}
            onUseTeamsign={buttonSources.makeTeamsignSource}
          />
        ))}
        {listing.signs.length === 0 && listing.pending.length === 0 && (
          <Card>
            <p className="muted">還沒有站位看板連上 FMS。看板的 FMS 位址要指向這台電腦。</p>
          </Card>
        )}
      </div>
      {manage && (
        <details className="teamsign-nodes">
          <summary>其他站位節點</summary>
          <StationNodesPanel />
        </details>
      )}
    </div>
  );
}

function StationSelect({
  value,
  taken,
  self,
  onChange,
  disabled,
}: {
  value: string;
  taken: Map<string, string>;
  self?: string;
  onChange: (station: string) => void;
  disabled?: boolean;
}) {
  return (
    <select value={value} disabled={disabled} onChange={(event) => onChange(event.target.value)}>
      <option value="">未分派</option>
      {stationNames.map((station) => {
        const holder = taken.get(station);
        const busy = holder !== undefined && holder !== self;
        return (
          <option key={station} value={station} disabled={busy}>
            {station}
            {busy ? `（${holder}）` : ""}
          </option>
        );
      })}
    </select>
  );
}

function PendingRow({
  pending,
  manage,
  taken,
  onDone,
}: {
  pending: Pending;
  manage: boolean;
  taken: Map<string, string>;
  onDone: () => Promise<void>;
}) {
  const [name, setName] = useState(pending.hello?.hostname ?? "");
  const [station, setStation] = useState(() => stationNames.find((candidate) => !taken.has(candidate)) ?? "");
  const { error, busy, run } = useAction();
  return (
    <li>
      <strong className="teamsign-code">{pending.code}</strong>
      <span className="muted">
        {pending.hello ? `${pending.hello.hostname} · ${pending.hello.deviceId} · ` : ""}
        {pending.ip}
      </span>
      {manage && (
        <form
          className="teamsign-pair"
          onSubmit={(event) => {
            event.preventDefault();
            void run(async () => {
              await apiSend("POST", "/api/v1/teamsigns/pair", { code: pending.code, name, station });
              await onDone();
            });
          }}
        >
          <input value={name} placeholder="名稱" onChange={(event) => setName(event.target.value)} />
          <StationSelect value={station} taken={taken} onChange={setStation} />
          <button disabled={busy || !name.trim()}>配對</button>
        </form>
      )}
      <ErrorText>{error}</ErrorText>
    </li>
  );
}

function Flag({ ok, good, bad }: { ok: boolean | undefined; good: string; bad: string }) {
  if (ok === undefined) return <span className="badge">{bad}？</span>;
  return <span className={ok ? "badge ok" : "badge danger"}>{ok ? good : bad}</span>;
}

function SignCard({
  sign,
  manage,
  taken,
  onDone,
  source,
  onUseTeamsign,
}: {
  sign: Sign;
  manage: boolean;
  taken: Map<string, string>;
  onDone: () => Promise<void>;
  /** The station's stop button source; undefined when unknown or unassigned. */
  source?: ButtonSource;
  onUseTeamsign: (station: string) => Promise<void>;
}) {
  const [name, setName] = useState(sign.name);
  useEffect(() => setName(sign.name), [sign.name]);
  const { error, busy, run } = useAction();
  const [testSound, setTestSound] = useState(testSounds[0].value);
  const breakRunning = Boolean(useField().presentation?.break);
  const status = sign.online ? sign.status : undefined;
  const inputsUnpowered = Boolean(status?.board?.inputsUnpowered ?? status?.board?.no12v);
  const capabilities = sign.hello?.capabilities ?? [];
  const send = (path: string, body: unknown) =>
    void run(async () => {
      await apiSend("POST", `/api/v1/teamsigns/${sign.id}/${path}`, body);
      await onDone();
    });
  const change = (fields: { name?: string; station?: string }) =>
    void run(async () => {
      await apiSend("PUT", `/api/v1/teamsigns/${sign.id}`, { name: fields.name ?? sign.name, station: fields.station ?? sign.station });
      await onDone();
    });

  return (
    <section className={`card teamsign-card${sign.online ? "" : " offline"}`}>
      <header className="teamsign-head">
        <span className="teamsign-station">{sign.station || "—"}</span>
        <div>
          <h2>{sign.name}</h2>
          <p className="muted">
            {sign.hello ? `${sign.hello.hostname} · v${sign.hello.version} · ` : ""}
            {sign.ip ?? ""}
          </p>
        </div>
        <span className={sign.online ? (sign.fresh ? "badge ok" : "badge warn") : "badge danger"}>
          {sign.online ? (sign.fresh ? "在線" : "無回報") : `離線 ${timeText(sign.lastSeenAt)}`}
        </span>
      </header>

      {status && (
        <div className="badges">
          <Flag ok={status.fms?.stream && status.fms?.watch} good="FMS 資料正常" bad="FMS 資料中斷" />
          <Flag ok={status.board?.connected} good="載板連線" bad="載板未連線" />
          {inputsUnpowered && <span className="badge danger">載板輸入沒電</span>}
          {status.buttons?.eStopPressed ? (
            <span className="badge danger">急停按下</span>
          ) : (
            <span className="badge ok">急停放開</span>
          )}
          {status.screens?.connected !== undefined && <span className="badge">{status.screens.connected} 塊螢幕</span>}
          {status.system?.tempC?.cpu !== undefined && <span className="badge">{status.system.tempC.cpu.toFixed(0)}°C</span>}
        </div>
      )}
      {sign.station && source && source !== "teamsign" && (
        <div className="warning teamsign-source">
          <p>
            {sign.station} 的急停按鈕來源是「{sourceNames[source]}」，這台看板的急停對 {sign.station} 沒有作用。
          </p>
          <button
            className="secondary small"
            disabled={busy}
            onClick={() => void run(() => onUseTeamsign(sign.station))}
          >
            把 {sign.station} 改成站位看板
          </button>
        </div>
      )}
      {sign.eStopStuck && <p className="warning">急停一直是按下狀態：請檢查載板的供電和急停接線。</p>}
      {inputsUnpowered && (
        <p className="warning">
          載板輸入沒電（五路輸入全部為 1），急停按鈕讀不到，看板回報按鈕斷線：按鈕來源是站位看板的站位不能開賽，比賽中機器人會被停用。
        </p>
      )}

      {manage && (
        <div className="teamsign-fields">
          <label className="settings-field">
            <span>名稱</span>
            <input value={name} onChange={(event) => setName(event.target.value)} onBlur={() => name !== sign.name && change({ name })} />
          </label>
          <label className="settings-field">
            <span>站位</span>
            <StationSelect
              value={sign.station}
              taken={taken}
              self={sign.name}
              disabled={busy}
              onChange={(station) => change({ station })}
            />
          </label>
        </div>
      )}

      {sign.online && (
        <div className="teamsign-controls">
          <label className="settings-field">
            <span>畫面</span>
            <select
              value={status?.forceScreen ?? ""}
              disabled={busy}
              onChange={(event) => send("force-screen", { screen: event.target.value })}
            >
              {forcedScreens.map((screen) => (
                <option key={screen.value} value={screen.value}>
                  {screen.label}
                  {/* Held on the countdown with no break running, a sign shows 0:00. */}
                  {screen.value === "break" && !breakRunning ? "（目前沒有休息）" : ""}
                </option>
              ))}
            </select>
          </label>
          {capabilities.includes("brightness") && status?.brightness !== undefined && (
            <label className="settings-field">
              <span>背光 {status.brightness}%</span>
              <input
                type="range"
                min="0"
                max="100"
                step="5"
                defaultValue={status.brightness}
                disabled={busy}
                onPointerUp={(event) => send("brightness", { brightness: Number(event.currentTarget.value) })}
                onKeyUp={(event) => send("brightness", { brightness: Number(event.currentTarget.value) })}
              />
            </label>
          )}
          {capabilities.includes("sound") && status?.sound && (
            <>
              <label className="check">
                <input
                  type="checkbox"
                  checked={status.sound.enabled ?? false}
                  disabled={busy}
                  onChange={(event) => send("sound", { enabled: event.target.checked })}
                />
                比賽音效
              </label>
              {status.sound.volume !== undefined && (
                <label className="settings-field">
                  <span>音量 {status.sound.volume}%</span>
                  <input
                    type="range"
                    min="0"
                    max="100"
                    step="5"
                    defaultValue={status.sound.volume}
                    disabled={busy}
                    onPointerUp={(event) => send("sound", { volume: Number(event.currentTarget.value) })}
                    onKeyUp={(event) => send("sound", { volume: Number(event.currentTarget.value) })}
                  />
                </label>
              )}
              <div className="teamsign-test-sound">
                <select value={testSound} disabled={busy} onChange={(event) => setTestSound(event.target.value)}>
                  {testSounds.map((sound) => (
                    <option key={sound.value} value={sound.value}>
                      {sound.label}
                    </option>
                  ))}
                </select>
                <button className="secondary small" disabled={busy} onClick={() => send("test-sound", { sound: testSound })}>
                  試播
                </button>
              </div>
            </>
          )}
          {capabilities.includes("displayPower") &&
            (sign.hello?.outputs ?? []).map((output) => (
              <label key={output} className="check">
                <input
                  type="checkbox"
                  checked={status?.displayPower?.[output] ?? true}
                  disabled={busy}
                  onChange={(event) => send("display-power", { output, on: event.target.checked })}
                />
                {output} 螢幕電源
              </label>
            ))}
        </div>
      )}

      <div className="actions">
        {sign.online && (
          <button className="secondary small" disabled={busy} onClick={() => send("identify", { seconds: identifySeconds })}>
            辨識
          </button>
        )}
        {manage && (
          <button
            className="secondary small"
            disabled={busy}
            onClick={async () => {
              if (!await askConfirm(`取消配對「${sign.name}」？這台看板要重新配對才能再用。`)) return;
              void run(async () => {
                await apiSend("DELETE", `/api/v1/teamsigns/${sign.id}`);
                await onDone();
              });
            }}
          >
            取消配對
          </button>
        )}
      </div>
      <ErrorText>{error}</ErrorText>
    </section>
  );
}
