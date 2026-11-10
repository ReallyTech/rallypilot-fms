import { useEffect, useState } from "react";
import { ApiError, apiGet, apiSend } from "../../api";
import { useField, type FieldSnapshot, type StationSnapshot } from "../../field";
import { Link } from "../../router";
import { Card, ErrorText, useAction, stationNames } from "../../ui";
import "./match.css";

const backupConfirmationProblem = "backup-confirmation";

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
                <td>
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
            {snapshot.matchType} #{snapshot.matchNumber} · {snapshot.state} · {snapshot.secondsRemaining} 秒{" "}
            {snapshot.fieldEStop && "場地 E-stop"}
          </h2>
          {snapshot.noDriverStations && <p>本場不使用 Driver Station</p>}
          {snapshot.dsService.warning && <p className="warning">{snapshot.dsService.warning}</p>}
          <StationTable snapshot={snapshot} />
        </>
      )}
    </Card>
  );
}
export function Lineup({ canRun }: { canRun: boolean }) {
  const { snapshot, match } = useField();
  const [teams, setTeams] = useState<number[]>([]);
  const [matchType, setMatchType] = useState("");
  const [played, setPlayed] = useState(false);
  const [count, setCount] = useState(3);
  const { error, busy, run } = useAction();
  const matchKey = match?.match?.key;
  useEffect(() => {
    setTeams(match?.match?.teams ?? []);
    if (matchKey) {
      apiGet<{ matches: { key: string; type: string; winner?: string }[] }>("/api/v1/matches")
        .then((data) => {
          const loaded = data.matches.find((entry) => entry.key === matchKey);
          setMatchType(loaded?.type ?? "");
          setPlayed(Boolean(loaded?.winner));
        })
        .catch(() => undefined);
    }
  }, [matchKey, JSON.stringify(match?.match?.teams)]);
  useEffect(() => {
    apiGet<{ teamsPerAlliance: number }>("/api/v1/event")
      .then((settings) => setCount(settings.teamsPerAlliance))
      .catch(() => undefined);
  }, []);
  if (!matchKey) return null;
  const locked = !canRun || matchType === "qualification" || snapshot?.state !== "pre_start";
  return (
    <Card title="出賽陣容">
      <p>{locked ? "陣容已鎖定（資格賽或已進入 Prestart）" : "修改後按套用重新載入比賽"}</p>
      <div className="actions">
        {stationNames.map(
          (station, index) =>
            index % 3 < count && (
              <label key={station}>
                {station}
                <input
                  type="number"
                  min="0"
                  value={teams[index] || ""}
                  disabled={locked || busy}
                  onChange={(event) =>
                    setTeams((current) =>
                      current.map((team, i) => (i === index ? Number(event.target.value) : team)),
                    )
                  }
                />
              </label>
            ),
        )}
      </div>
      <button
        disabled={locked || busy}
        onClick={() =>
          run(async () => {
            const lineup = { key: matchKey, replay: played, teams };
            try {
              await apiSend("POST", "/api/v1/match/load", lineup);
            } catch (failure) {
              // A team from outside the alliance stays on it for good, so this asks first.
              if (!(failure instanceof ApiError && failure.problemType.endsWith(backupConfirmationProblem))) {
                throw failure;
              }
              if (window.confirm(`${failure.message}。確定要加入？`)) {
                await apiSend("POST", "/api/v1/match/load", { ...lineup, confirmBackup: true });
              }
            }
          })
        }
      >
        套用陣容
      </button>
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}
export function OptionsTab() {
  const [timing, setTiming] = useState<Record<string, number>>({});
  const { error, run } = useAction();
  useEffect(() => {
    void run(async () => {
      const settings = await apiGet<{ seasonId: string; phaseSeconds: Record<string, number> }>(
        "/api/v1/event",
      );
      const catalog = await apiGet<{
        seasons: { info: { id: string }; phases: { name: string; defaultSeconds: number }[] }[];
      }>("/api/v1/seasons");
      const selected = catalog.seasons.find((season) => season.info.id === settings.seasonId);
      setTiming({
        ...Object.fromEntries((selected?.phases ?? []).map((phase) => [phase.name, phase.defaultSeconds])),
        ...settings.phaseSeconds,
      });
    });
  }, [run]);
  return (
    <Card title="選項">
      <p>階段時間（唯讀）</p>
      {Object.entries(timing ?? {}).map(([phase, seconds]) => (
        <p key={phase}>
          {phase}：{seconds} 秒
        </p>
      ))}
      <Link href="/event/wizard/settings">前往活動設定</Link>
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}
