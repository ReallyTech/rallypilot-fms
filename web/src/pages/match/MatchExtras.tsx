import { useEffect, useState } from "react";
import { stopPathLost, useField, type FieldSnapshot, type StationSnapshot } from "../../field";
import { Card, ErrorText } from "../../ui";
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
                <td>{station.link.batteryVolts.toFixed(1)} V</td>
                <td>{station.link.tripTimeMs} ms</td>
                <td>{station.link.missedPackets}</td>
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
export function FieldMonitorPage() {
  const { snapshot, connected } = useField();
  return (
    <Card title="場地監控">
      <ErrorText>{!connected && "場地連線中斷"}</ErrorText>
      {snapshot && (
        <>
          <h2>
            {fieldMatchLabel(snapshot.matchType, snapshot.matchNumber)} · {fieldStateLabels[snapshot.state] ?? snapshot.state} ·{" "}
            {snapshot.secondsRemaining} 秒 {snapshot.fieldEStop && "場地急停"}
          </h2>
          {snapshot.noDriverStations && <p>本場不使用 Driver Station</p>}
          {snapshot.dsService.warning && <p className="warning">{translate(snapshot.dsService.warning)}</p>}
          <StationTable snapshot={snapshot} />
        </>
      )}
    </Card>
  );
}
