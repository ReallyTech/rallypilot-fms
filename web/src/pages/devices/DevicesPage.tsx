import { useEffect, useState } from "react";
import {
  getDevices,
  getDevicesStatus,
  saveDevices,
  testDevice,
  type FieldDevices,
  type DevicesStatus,
  type ButtonSource,
} from "../../api";
import { useField } from "../../field";
import { Card, ErrorText, stationNames, useAction } from "../../ui";
import { StationNodesPanel } from "./StationNodesPanel";
import "./devices.css";

const stateLabels = { disabled: "停用", unknown: "未知", ok: "正常", configuring: "設定中", error: "錯誤" };
export function DevicesPage() {
  const [settings, setSettings] = useState<FieldDevices | null>(null);
  const [status, setStatus] = useState<DevicesStatus | null>(null);
  const [loadError, setLoadError] = useState("");
  const [pollError, setPollError] = useState("");
  const [message, setMessage] = useState("");
  const action = useAction();
  const { snapshot, connected } = useField();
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
  function test(device: "access_point" | "router" | "plc") {
    setMessage("");
    void action.run(async () => {
      await testDevice(device);
      setMessage("連線測試成功");
    });
  }
  if (!settings)
    return (
      <div className="devices-page">
        <ErrorText>{loadError}</ErrorText>
        <p>載入設備設定中</p>
      </div>
    );
  const update = (fields: Partial<FieldDevices>) => setSettings({ ...settings, ...fields });
  return (
    <div className="devices-page">
      <h2>場地設備</h2>
      <ErrorText>{pollError}</ErrorText>
      <form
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
          <Card title="一般">
            <label>
              <input
                type="checkbox"
                role="switch"
                checked={settings.manageNetwork}
                onChange={(event) => update({ manageNetwork: event.target.checked })}
              />
              管理場地網路
            </label>
            <label>
              <input
                type="checkbox"
                role="switch"
                checked={settings.driverStationLite}
                onChange={(event) => update({ driverStationLite: event.target.checked })}
              />
              Driver Station Lite 模式
            </label>
            <p>沒有站位按鈕的隊伍可繼續使用空白鍵停止機器人。</p>
            <label>
              Prestart 逾時（秒）
              <input
                type="number"
                min="5"
                max="300"
                required
                value={settings.prestartTimeoutSeconds}
                onChange={(event) => update({ prestartTimeoutSeconds: Number(event.target.value) })}
              />
            </label>
          </Card>
          <Card title="基地台 (VH-113)">
            <label>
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
              <input
                type="number"
                min="1"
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
            <button type="button" onClick={() => test("access_point")}>
              測試連線
            </button>
            <p>
              <span className={`device-dot ${status?.network.accessPoint.state === "ok" ? "good" : "bad"}`} />
              {status ? stateLabels[status.network.accessPoint.state] : "等待狀態"}{" "}
              {status?.network.accessPoint.error}
            </p>
          </Card>
          <Card title="路由器 (OpenWrt)">
            <label>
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
                  onChange={(event) => update({ router: { ...settings.router, [key]: event.target.value } })}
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
            <button type="button" onClick={() => test("router")}>
              測試連線
            </button>
            <p>
              <span className={`device-dot ${status?.network.router.state === "ok" ? "good" : "bad"}`} />
              {status ? stateLabels[status.network.router.state] : "等待狀態"} {status?.network.router.error}
            </p>
          </Card>
          <Card title="場地 PLC">
            <label>
              <input
                type="checkbox"
                role="switch"
                checked={settings.plc.enabled}
                onChange={(event) => update({ plc: { ...settings.plc, enabled: event.target.checked } })}
              />
              啟用 PLC
            </label>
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
                onChange={(event) => update({ plc: { ...settings.plc, unitId: Number(event.target.value) } })}
              />
            </label>
            <button type="button" onClick={() => test("plc")}>
              測試連線
            </button>
            <p>
              <span className={`device-dot ${status?.plc.healthy ? "good" : "bad"}`} />
              {!status
                ? "等待狀態"
                : !status.plc.enabled
                  ? "停用"
                  : status.plc.connected
                    ? status.plc.healthy
                      ? "正常"
                      : "異常"
                    : "未連線"}{" "}
              {status?.plc.error} · {status?.plc.cycleMs ?? "—"} ms · 最後正常：
              {status?.plc.lastGoodAt || "—"}
            </p>
          </Card>
          <Card title="站位按鈕">
            <ErrorText>{!connected && "場地串流未連線，狀態可能過時"}</ErrorText>
            <div className="device-grid">
              {stationNames.map((station, index) => (
                <label key={station}>
                  {station}
                  <select
                    value={settings.buttonSources[index]}
                    onChange={(event) =>
                      update({
                        buttonSources: settings.buttonSources.map((source, position) =>
                          position === index ? (event.target.value as ButtonSource) : source,
                        ),
                      })
                    }
                  >
                    <option value="none">無</option>
                    <option value="node">站位節點</option>
                    <option value="plc" disabled={!settings.plc.enabled}>
                      PLC
                    </option>
                  </select>
                  <span>
                    {snapshot?.stations.find((entry) => entry.station === station)?.buttons?.healthy
                      ? "正常"
                      : "未就緒"}
                  </span>
                </label>
              ))}
            </div>
          </Card>
          <ErrorText>{action.error}</ErrorText>
          <p role="status">{message}</p>
          <button disabled={action.busy}>儲存</button>
        </fieldset>
      </form>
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
                <tr key={index}>
                  <th>{stationNames[index]}</th>
                  <td>{wifi.team || "—"}</td>
                  <td>{wifi.linked ? "已連線" : "未連線"}</td>
                  <td aria-label={`品質 ${wifi.quality} / 4`}>
                    {"▮".repeat(Math.max(0, Math.min(4, wifi.quality)))}
                    {"▯".repeat(4 - Math.max(0, Math.min(4, wifi.quality)))}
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
      <StationNodesPanel />
    </div>
  );
}
function Password({
  value,
  configured,
  onChange,
}: {
  value?: string;
  configured: boolean;
  onChange: (value: string | undefined) => void;
}) {
  return (
    <div>
      <label>
        密碼
        <input
          type="password"
          autoComplete="new-password"
          placeholder={configured ? "已設定" : "尚未設定"}
          value={value ?? ""}
          onChange={(event) => onChange(event.target.value || undefined)}
        />
      </label>
      <button type="button" onClick={() => onChange("")}>
        清除密碼
      </button>
      {value === "" && <span>儲存後清除密碼</span>}
    </div>
  );
}
