import { useEffect, useState } from "react";
import { stopPathLost, useField, type FieldSnapshot, type StationSnapshot } from "../../field";
import { getStationNodes, type StationNode } from "../../api";
import { Link } from "../../router";
import { Card, ErrorText, formatTimestamp } from "../../ui";
import { ServiceStrip } from "../status/ServiceStatus";
import "./match.css";
import { translate } from "../../messages";
import { fieldMatchLabel, fieldStateLabels } from "../../matchName";

/** Names where a station's stop buttons come from, as shown in the stop column. */
const buttonSourceLabels: Record<string, string> = { node: "節點按鈕", plc: "PLC 按鈕" };

export function StationTable({ snapshot }: { snapshot: FieldSnapshot }) {
  const mismatchDelayMs = 1000;
  const [mismatches, setMismatches] = useState<Record<string, { identity: string; since: number }>>({});
  const [now, setNow] = useState(Date.now);
  const mismatchIdentity = JSON.stringify(
    snapshot.stations.map((station) => [
      station.station,
      snapshot.state === "running" &&
      station.link.dsReported?.valid &&
      station.enabled !== station.link.dsReported.enabled
        ? String(station.team) + ":" + String(station.enabled)
        : "",
    ]),
  );
  useEffect(() => {
    const timestamp = Date.now();
    setMismatches((previous) =>
      Object.fromEntries(
        (JSON.parse(mismatchIdentity) as [string, string][])
          .filter(([, identity]) => identity)
          .map(([station, identity]) => [
            station,
            previous[station]?.identity === identity ? previous[station] : { identity, since: timestamp },
          ]),
      ),
    );
    setNow(timestamp);
    const timer = window.setTimeout(() => setNow(Date.now()), mismatchDelayMs);
    return () => window.clearTimeout(timer);
  }, [mismatchIdentity]);
  const hasMismatch = (station: StationSnapshot) => {
    const mismatch = mismatches[station.station];
    return (
      snapshot.state === "running" &&
      station.link.dsReported?.valid &&
      station.enabled !== station.link.dsReported.enabled &&
      mismatch?.identity === String(station.team) + ":" + String(station.enabled) &&
      now - mismatch.since >= mismatchDelayMs
    );
  };
  const signal = (value: boolean) => (snapshot.noDriverStations ? "不使用 DS" : value ? "連線" : "未連線");
  return (
    <div className="table-wrap">
      <table className="monitor">
        <thead>
          <tr>
            {["站位 / 隊伍", "狀態", "DS", "Radio", "RIO", "機器人", "電池", "往返", "遺失封包", "停止"].map(
              (label) => (
                <th key={label}>{label}</th>
              ),
            )}
          </tr>
        </thead>
        <tbody>
          {snapshot.stations
            .filter((station) => station.team !== 0)
            .map((station) => (
              <tr
                key={station.station}
                className={
                  station.bypass
                    ? "bypassed"
                    : station.eStop || station.aStop || stopPathLost(snapshot, station)
                      ? "stopped"
                      : station.link.wrongStation
                      ? "wrong"
                      : snapshot.noDriverStations || station.link.robot
                        ? "ready"
                        : "missing"
                }
              >
                <th>
                  {station.station} / {station.team}
                </th>
                <td>
                  {station.bypass
                    ? "Bypass"
                    : station.eStop
                      ? "E-stop"
                      : station.aStop
                        ? "A-stop"
                        : stopPathLost(snapshot, station)
                          ? `停用（${stopPathLost(snapshot, station)}）`
                          : station.link.wrongStation
                      ? `請移至 ${station.link.wrongStation}`
                      : snapshot.noDriverStations || station.link.robot
                        ? "就緒"
                        : "未連線"}
                </td>
                <td>
                  {signal(station.link.ds)}
                  {station.link.dsReported?.valid && (
                    <small className={hasMismatch(station) ? "error" : "muted"} style={{ display: "block" }}>
                      DS：
                      {station.link.dsReported.auto
                        ? "自動"
                        : station.link.dsReported.teleop
                          ? "手動"
                          : "測試"}{" "}
                      {station.link.dsReported.enabled ? "啟用" : "停用"}
                      {hasMismatch(station) && " · 與場地不符"}
                    </small>
                  )}
                </td>
                <td>{signal(station.link.radio)}</td>
                <td>{signal(station.link.rio)}</td>
                <td>{signal(station.link.robot)}</td>
                {/* Without a Driver Station there is nothing measured, and zeros would read as readings. */}
                <td>{station.link.robot ? `${station.link.batteryVolts.toFixed(1)} V` : "—"}</td>
                <td>{station.link.ds ? `${station.link.tripTimeMs} ms` : "—"}</td>
                <td>{station.link.ds ? station.link.missedPackets : "—"}</td>
                <td className={station.eStop || station.aStop ? "stop-cell" : undefined}>
                  {station.eStop ? "E-stop" : station.aStop ? "A-stop" : "—"}
                  {station.refereeEStop && "・裁判急停"}
                  {station.buttons && station.buttons.source !== "none" && (
                    <div className={station.buttons.healthy ? "muted" : "error"}>
                      {buttonSourceLabels[station.buttons.source]}
                      {station.buttons.healthy ? "" : "未連線"}
                    </div>
                  )}
                </td>
              </tr>
            ))}
        </tbody>
      </table>
    </div>
  );
}
/** How often the field monitor rereads the station nodes, which have no live stream of their own. */
const nodePollMs = 2000;

/** Each paired station node, so the FTA sees which button box went quiet without leaving the monitor. */
function StationNodeList() {
  const [nodes, setNodes] = useState<StationNode[] | null>(null);
  useEffect(() => {
    let active = true;
    let timer: number | undefined;
    async function poll() {
      try {
        const result = await getStationNodes();
        if (active) setNodes(result.nodes);
      } catch {
        if (active) setNodes(null);
      } finally {
        if (active) timer = window.setTimeout(poll, nodePollMs);
      }
    }
    void poll();
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, []);
  if (!nodes || nodes.length === 0) return null;
  return (
    <div className="monitor-row">
      <span className="muted">站位節點：</span>
      {[...nodes]
        .sort((first, second) => first.station.localeCompare(second.station))
        .map((node) => (
          <span key={node.id} className={node.online ? "badge ok" : "badge danger"}>
            {node.station}
            {node.label && ` ${node.label}`}{" "}
            {node.online ? "在線" : `離線（最後回報 ${formatTimestamp(node.lastSeen, "從未")}）`}
          </span>
        ))}
      <Link href="/teamsigns">配對與設定 →</Link>
    </div>
  );
}

/** The start conditions match control shows, so the FTA can clear them from here. */
function StartConditions({ snapshot }: { snapshot: FieldSnapshot }) {
  if (snapshot.state !== "pre_start") return null;
  return (
    <div className="monitor-row">
      <span className="muted">開始條件：</span>
      {snapshot.canStart ? (
        <span className="badge ok">全部就緒</span>
      ) : (
        snapshot.startConditions.map((condition) => (
          <span key={`${condition.code}-${condition.station ?? ""}`} className="badge warn">
            {translate(condition.message)}
          </span>
        ))
      )}
    </div>
  );
}

export function FieldMonitorPage() {
  const { snapshot, connected } = useField();
  const loaded = snapshot !== null && snapshot.stations.some((station) => station.team !== 0);
  return (
    <Card title="場地監控">
      <ErrorText>{!connected && "場地連線中斷"}</ErrorText>
      <ServiceStrip />
      <StationNodeList />
      {snapshot && (
        <>
          {snapshot.fieldEStop && <p className="error">場地急停已按下</p>}
          <h2>
            {fieldMatchLabel(snapshot.matchType, snapshot.matchNumber)} · {fieldStateLabels[snapshot.state] ?? snapshot.state}
            {snapshot.state !== "idle" && ` · ${snapshot.secondsRemaining} 秒`}
          </h2>
          <StartConditions snapshot={snapshot} />
          {snapshot.noDriverStations && <p>本場不使用 Driver Station</p>}
          {snapshot.dsService.warning && <p className="warning">{translate(snapshot.dsService.warning)}</p>}
          {loaded ? <StationTable snapshot={snapshot} /> : <p className="muted">載入比賽後會在這裡顯示六個站位。</p>}
        </>
      )}
    </Card>
  );
}
