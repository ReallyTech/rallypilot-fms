import { useEffect, useState } from "react";
import {
  getDevices,
  getDevicesStatus,
  saveDevices,
  testDevice,
  type FieldDevices,
  type DevicesStatus,
  type DeviceStatus,
  type ButtonSource,
} from "../../api";
import { useField } from "../../field";
import { Card, ErrorText, formatTimestamp, stationNames, useAction } from "../../ui";
import "./devices.css";
import { translate } from "../../messages";
import { Link } from "../../router";

interface PLCPoint {
  name: string;
  label: string;
  defaultAddress: number;
}
interface PLCPoints {
  counters: PLCPoint[];
  outputs: PLCPoint[];
}

type TestTarget = "access_point" | "router" | "plc";

const stateLabels: Record<DeviceStatus["state"], string> = {
  disabled: "停用",
  unknown: "未知",
  ok: "正常",
  configuring: "設定中",
  error: "錯誤",
};

/** The number of bars the Wi-Fi quality column draws. */
const wifiQualityBars = 4;

export function DevicesPage() {
  const [points, setPoints] = useState<PLCPoints>({ counters: [], outputs: [] });
  useEffect(() => {
    void Promise.all([
      fetch("/api/v1/seasons").then((response) => response.json()),
      fetch("/api/v1/event").then((response) => response.json()),
    ])
      .then(([seasons, event]) => {
        const selected = seasons.seasons.find(
          (entry: { info: { id: string } }) => entry.info.id === event.seasonId,
        );
        if (selected?.info.plcPoints) setPoints(selected.info.plcPoints);
      })
      .catch(() => {});
  }, []);
  const [settings, setSettings] = useState<FieldDevices | null>(null);
  const [status, setStatus] = useState<DevicesStatus | null>(null);
  const [loadError, setLoadError] = useState("");
  const [pollError, setPollError] = useState("");
  const [message, setMessage] = useState("");
  const action = useAction();
  const { snapshot, connected } = useField();
  const livePoints = snapshot?.fieldIO as
    | { counters?: Record<string, number>; season?: Record<string, boolean> }
    | undefined;
  useEffect(() => {
    let active = true;
    let timer: number | undefined;
    getDevices()
      .then((value) => {
        if (active) setSettings(value);
      })
      .catch((failure: unknown) => {
        if (active) setLoadError(failure instanceof Error ? failure.message : "無法載入設備設定");
      });
    async function poll() {
      try {
        const value = await getDevicesStatus();
        if (active) {
          setStatus(value);
          setPollError("");
        }
      } catch (failure) {
        if (active) setPollError(failure instanceof Error ? failure.message : "無法取得設備狀態");
      } finally {
        if (active) timer = window.setTimeout(poll, 2000);
      }
    }
    void poll();
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, []);
  if (!settings)
    return (
      <div className="devices-page">
        <ErrorText>{loadError}</ErrorText>
        <p>載入設備設定中</p>
      </div>
    );
  const update = (fields: Partial<FieldDevices>) => {
    setMessage("");
    setSettings({ ...settings, ...fields });
  };
  const plcSummary = !status
    ? "等待狀態"
    : !status.plc.enabled
      ? "停用"
      : !status.plc.connected
        ? "未連線"
        : status.plc.healthy
          ? `正常 · 週期 ${status.plc.cycleMs < 1 ? "<1" : status.plc.cycleMs} ms`
          : "異常";
  const fieldAddressWarning = snapshot?.dsService.warning;
  return (
    <div className="devices-page split-layout">
      <form
        className="split-main"
        onSubmit={(event) => {
          event.preventDefault();
          setMessage("");
          void action.run(async () => {
            await saveDevices(settings);
            setSettings({
              ...settings,
              accessPoint: {
                ...settings.accessPoint,
                passwordSet:
                  settings.accessPoint.password === undefined
                    ? settings.accessPoint.passwordSet
                    : Boolean(settings.accessPoint.password),
                password: undefined,
              },
              router: {
                ...settings.router,
                passwordSet:
                  settings.router.password === undefined
                    ? settings.router.passwordSet
                    : Boolean(settings.router.password),
                password: undefined,
              },
            });
            setMessage("設定已儲存");
          });
        }}
      >
        <fieldset disabled={action.busy}>
          <Card title="Driver Station">
            {/* The FMS host's field address is checked, not set: the warning is the whole setting. */}
            {fieldAddressWarning ? (
              <p className="warning">{fieldAddressWarning}</p>
            ) : (
              <p className="ok-text">{snapshot?.dsService.ready ? "Driver Station 服務正常。" : "等待 Driver Station 服務。"}</p>
            )}
            <div className="device-switches">
              <label className="check">
                <input
                  type="checkbox"
                  role="switch"
                  checked={settings.manageNetwork}
                  onChange={(event) => update({ manageNetwork: event.target.checked })}
                />
                管理場地網路
              </label>
              <label className="check">
                <input
                  type="checkbox"
                  role="switch"
                  checked={settings.driverStationLite}
                  onChange={(event) => update({ driverStationLite: event.target.checked })}
                />
                Driver Station Lite 模式
              </label>
            </div>
            <p className="muted">
              關閉「管理場地網路」時，載入比賽不會設定基地台與路由器。Lite
              模式讓沒有站位按鈕的隊伍以空白鍵停止機器人。
            </p>
            <div className="device-fields">
              <label>
                網路設定逾時（秒）
                <input
                  type="number"
                  min="5"
                  max="300"
                  required
                  value={settings.networkTimeoutSeconds}
                  onChange={(event) => update({ networkTimeoutSeconds: Number(event.target.value) })}
                />
              </label>
            </div>
          </Card>
          <Card title="AP（VH-113 基地台）">
            <label className="check">
              <input
                type="checkbox"
                role="switch"
                checked={settings.accessPoint.enabled}
                onChange={(event) =>
                  update({ accessPoint: { ...settings.accessPoint, enabled: event.target.checked } })
                }
              />
              啟用基地台
            </label>
            <div className="device-fields">
              <label>
                位址
                <input
                  value={settings.accessPoint.address}
                  onChange={(event) =>
                    update({ accessPoint: { ...settings.accessPoint, address: event.target.value } })
                  }
                />
              </label>
              <label>
                頻道
                {/* Matches the server, which keeps 0 when no channel was ever set. */}
                <input
                  type="number"
                  min="0"
                  max="233"
                  value={settings.accessPoint.channel}
                  onChange={(event) =>
                    update({ accessPoint: { ...settings.accessPoint, channel: Number(event.target.value) } })
                  }
                />
              </label>
              <Password
                value={settings.accessPoint.password}
                configured={settings.accessPoint.passwordSet}
                onChange={(password) => update({ accessPoint: { ...settings.accessPoint, password } })}
              />
            </div>
            <DeviceCheck
              settings={settings}
              device="access_point"
              healthy={status?.network.accessPoint.state === "ok"}
              summary={networkSummary(status?.network.accessPoint)}
            />
          </Card>
          <Card title="Switch（OpenWrt 路由器）">
            <label className="check">
              <input
                type="checkbox"
                role="switch"
                checked={settings.router.enabled}
                onChange={(event) =>
                  update({ router: { ...settings.router, enabled: event.target.checked } })
                }
              />
              啟用路由器
            </label>
            <div className="device-fields">
              {(
                [
                  ["address", "位址"],
                  ["username", "使用者名稱"],
                  ["deviceTemplate", "VLAN 裝置名稱（含 %d）"],
                ] as const
              ).map(([key, label]) => (
                <label key={key}>
                  {label}
                  <input
                    value={settings.router[key]}
                    onChange={(event) =>
                      update({ router: { ...settings.router, [key]: event.target.value } })
                    }
                  />
                </label>
              ))}
              <label>
                閘道主機號
                <input
                  type="number"
                  min="1"
                  max="254"
                  value={settings.router.gatewayHost}
                  onChange={(event) =>
                    update({ router: { ...settings.router, gatewayHost: Number(event.target.value) } })
                  }
                />
              </label>
              <Password
                value={settings.router.password}
                configured={settings.router.passwordSet}
                onChange={(password) => update({ router: { ...settings.router, password } })}
              />
            </div>
            <DeviceCheck
              settings={settings}
              device="router"
              healthy={status?.network.router.state === "ok"}
              summary={networkSummary(status?.network.router)}
            />
          </Card>
          <Card title="PLC">
            <label className="check">
              <input
                type="checkbox"
                role="switch"
                checked={settings.plc.enabled}
                onChange={(event) => update({ plc: { ...settings.plc, enabled: event.target.checked } })}
              />
              啟用 PLC
            </label>
            <div className="device-fields">
              <label>
                位址
                <input
                  value={settings.plc.address}
                  onChange={(event) => update({ plc: { ...settings.plc, address: event.target.value } })}
                />
              </label>
              <label>
                單元 ID
                <input
                  type="number"
                  min="0"
                  max="255"
                  value={settings.plc.unitId}
                  onChange={(event) =>
                    update({ plc: { ...settings.plc, unitId: Number(event.target.value) } })
                  }
                />
              </label>
            </div>
            {(["counters", "outputs"] as const).map((kind) => (
              <div key={kind}>
                <h4>{kind === "counters" ? "計數器 (holding register)" : "輸出 (coil)"}</h4>
                <div className="device-fields">
                  {(points[kind] ?? []).map((point) => (
                    <label key={point.name}>
                      {translate(point.label)}{" "}
                      {kind === "counters" ? (
                        (livePoints?.counters?.[point.name] ?? "—")
                      ) : (
                        <span style={{ color: livePoints?.season?.[point.name] ? "limegreen" : "gray" }}>
                          ●
                        </span>
                      )}
                      <input
                        type="number"
                        min={kind === "outputs" ? 8 : 0}
                        placeholder={String(point.defaultAddress)}
                        value={settings.plc.points?.[point.name] ?? ""}
                        onChange={(event) => {
                          const addresses = { ...settings.plc.points };
                          if (event.target.value === "") delete addresses[point.name];
                          else addresses[point.name] = Number(event.target.value);
                          update({ plc: { ...settings.plc, points: addresses } });
                        }}
                      />
                    </label>
                  ))}
                </div>
              </div>
            ))}
            <DeviceCheck
              settings={settings}
              device="plc"
              healthy={Boolean(status?.plc.healthy)}
              summary={plcSummary}
              detail={
                status?.plc.enabled
                  ? [translate(status.plc.error), `最後正常 ${formatTimestamp(status.plc.lastGoodAt)}`]
                      .filter(Boolean)
                      .join(" · ")
                  : undefined
              }
            />
          </Card>
          <Card title="站位按鈕">
            <p className="muted">
              設定每個站位的急停按鈕來源。已設定來源的站位在按鈕斷線時無法開始比賽，除非 Bypass。
            </p>
            <ErrorText>{!connected && "場地串流未連線，狀態可能過時"}</ErrorText>
            <div className="device-grid">
              {stationNames.map((station, index) => {
                const source = settings.buttonSources[index];
                const healthy = snapshot?.stations.find((entry) => entry.station === station)?.buttons
                  ?.healthy;
                return (
                  <label key={station}>
                    {station}
                    <select
                      value={source}
                      onChange={(event) =>
                        update({
                          buttonSources: settings.buttonSources.map((current, position) =>
                            position === index ? (event.target.value as ButtonSource) : current,
                          ),
                        })
                      }
                    >
                      <option value="none">無</option>
                      <option value="node">站位節點</option>
                      <option value="teamsign">站位看板</option>
                      <option value="plc" disabled={!settings.plc.enabled}>
                        PLC
                      </option>
                    </select>
                    {source === "none" ? (
                      <span className="muted">不使用按鈕</span>
                    ) : (
                      <span className={healthy ? "ok-text" : "error"}>{healthy ? "正常" : "未就緒"}</span>
                    )}
                  </label>
                );
              })}
            </div>
          </Card>
          <div className="device-save">
            <button disabled={action.busy}>儲存設定</button>
            <span role="status" className="ok-text">
              {message}
            </span>
            <ErrorText>{action.error}</ErrorText>
          </div>
        </fieldset>
      </form>
      <div className="split-side">
        <ErrorText>{pollError}</ErrorText>
        <Card title="Wi-Fi">
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  {["站位", "隊伍", "連線", "品質", "SNR", "接收 Mbps", "傳送 Mbps", "頻寬 Mbps"].map(
                    (label) => (
                      <th key={label}>{label}</th>
                    ),
                  )}
                </tr>
              </thead>
              <tbody>
                {status?.network.wifi.map((wifi, index) => (
                  <tr key={stationNames[index]}>
                    <th>{stationNames[index]}</th>
                    <td>{wifi.team || "—"}</td>
                    <td className={wifi.linked ? "ok-text" : "muted"}>{wifi.linked ? "已連線" : "未連線"}</td>
                    <td>
                      <QualityBars quality={wifi.quality} />
                    </td>
                    <td>{wifi.signalNoiseDb} dB</td>
                    <td>{wifi.rxMbps}</td>
                    <td>{wifi.txMbps}</td>
                    <td>{wifi.bandwidthMbps}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Card>
        <Card title="站位看板與節點">
          <p className="muted">
            站位看板和其他站位節點的配對、分派都移到 <Link href="/teamsigns">輸出 › 站位看板</Link>。
          </p>
        </Card>
      </div>
    </div>
  );
}

/** Describes an access point or router status in one line. */
function networkSummary(status: DeviceStatus | undefined): string {
  if (!status) return "等待狀態";
  return status.error ? `${stateLabels[status.state]} · ${translate(status.error)}` : stateLabels[status.state];
}

/** Shows a device's live status next to a button that tests its connection. */
function DeviceCheck({
  settings,
  device,
  healthy,
  summary,
  detail,
}: {
  /** The form as it stands, so a test checks what is typed before it is saved. */
  settings: FieldDevices;
  device: TestTarget;
  healthy: boolean;
  summary: string;
  detail?: string;
}) {
  const test = useAction();
  const [passed, setPassed] = useState(false);
  return (
    <div className="device-check">
      <button
        type="button"
        className="secondary"
        disabled={test.busy}
        onClick={() => {
          setPassed(false);
          void test.run(async () => {
            await testDevice(device, settings);
            setPassed(true);
          });
        }}
      >
        {test.busy ? "測試中…" : "測試連線"}
      </button>
      <span>
        <span className={`device-dot ${healthy ? "good" : "bad"}`} />
        {summary}
      </span>
      {detail && <span className="muted">{detail}</span>}
      {passed && <span className="ok-text">通過</span>}
      <ErrorText>{test.error}</ErrorText>
    </div>
  );
}

/** Draws Wi-Fi link quality as a row of bars. */
function QualityBars({ quality }: { quality: number }) {
  const lit = Math.max(0, Math.min(wifiQualityBars, quality));
  return (
    <span className="quality-bars" role="img" aria-label={`品質 ${lit} / ${wifiQualityBars}`}>
      {Array.from({ length: wifiQualityBars }, (_, bar) => (
        <span key={bar} className={bar < lit ? "lit" : undefined} />
      ))}
    </span>
  );
}

/**
 * A write-only password field. Leaving it empty keeps the stored password; the
 * clear button sends an empty password so the server removes it.
 */
function Password({
  value,
  configured,
  onChange,
}: {
  value?: string;
  configured: boolean;
  onChange: (value: string | undefined) => void;
}) {
  const clearing = value === "";
  return (
    <label>
      密碼
      <input
        type="password"
        autoComplete="new-password"
        placeholder={clearing ? "儲存後清除" : configured ? "已設定（留空則不變）" : "尚未設定"}
        value={value ?? ""}
        onChange={(event) => onChange(event.target.value || undefined)}
      />
      {configured && !value && (
        <span className="device-password-actions">
          {clearing ? (
            <>
              <span className="muted">儲存後會清除密碼</span>
              <button type="button" className="secondary small" onClick={() => onChange(undefined)}>
                復原
              </button>
            </>
          ) : (
            <button type="button" className="secondary small" onClick={() => onChange("")}>
              清除密碼
            </button>
          )}
        </span>
      )}
    </label>
  );
}
