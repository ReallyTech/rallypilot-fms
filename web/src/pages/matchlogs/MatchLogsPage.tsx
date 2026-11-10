import { useEffect, useState, type FormEvent } from "react";
import { getMatchLogs, getTeamLogs, type MatchLogRecording, type TeamPlay } from "../../api";
import { Link, navigate, useQueryParam } from "../../router";
import { Card, ErrorText } from "../../ui";
import { PlayLogView } from "./PlayLogView";
import { formatMatchTime, formatStartedAt } from "./samples";
import "./matchlogs.css";

/** Battery readings at or below this many volts are marked as low. */
const lowBatteryVolts = 8;
const redStationCount = 3;

export const playLogHref = (key: string, play: number) =>
  `/match-logs?${new URLSearchParams({ match: key, play: String(play) })}`;
export const teamLogHref = (team: number) => `/match-logs?team=${team}`;

/**
 * Recorded field data after each match: a list of plays, one play in detail,
 * or one team across its plays. The view lives in the URL so links and reloads keep it.
 */
export function MatchLogsPage() {
  const [matchKey] = useQueryParam("match", "");
  const [play] = useQueryParam("play", "");
  const [team] = useQueryParam("team", "");
  if (matchKey && play) return <PlayLogView matchKey={matchKey} play={Number(play)} />;
  return (
    <div className="match-logs">
      <TeamSearch team={team} />
      {team ? <TeamLogs team={Number(team)} /> : <RecordingList />}
    </div>
  );
}

function TeamSearch({ team }: { team: string }) {
  const [draft, setDraft] = useState(team);
  useEffect(() => setDraft(team), [team]);
  function search(event: FormEvent) {
    event.preventDefault();
    const number = Number.parseInt(draft, 10);
    navigate(number > 0 ? teamLogHref(number) : "/match-logs");
  }
  return (
    <form className="log-search" onSubmit={search}>
      <label>
        隊號
        <input inputMode="numeric" value={draft} placeholder="例如 254" onChange={(event) => setDraft(event.target.value)} />
      </label>
      <button type="submit">查看隊伍</button>
      {team && (
        <Link href="/match-logs" className="secondary">
          回到所有場次
        </Link>
      )}
    </form>
  );
}

/** Loads data once per key and reports failures in Chinese from the API. */
function useLoaded<T>(load: () => Promise<T>, key: string): { data: T | null; error: string } {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    let active = true;
    setData(null);
    setError("");
    load()
      .then((loaded) => active && setData(loaded))
      .catch((failure: Error) => active && setError(failure.message));
    return () => {
      active = false;
    };
    // The key stands for everything load depends on.
  }, [key]);
  return { data, error };
}

function RecordingList() {
  const { data, error } = useLoaded(getMatchLogs, "all");
  return (
    <Card title="比賽記錄">
      <ErrorText>{error}</ErrorText>
      {data && data.recordings.length === 0 && <p>還沒有任何比賽記錄。比賽開始後會自動記錄。</p>}
      {data && data.recordings.length > 0 && (
        <div className="table-wrap">
          <table className="log-table">
            <thead>
              <tr>
                <th>場次</th>
                <th>開始</th>
                <th>長度</th>
                <th>紅方</th>
                <th>藍方</th>
              </tr>
            </thead>
            <tbody>
              {data.recordings.map((recording) => (
                <RecordingRow key={`${recording.key}/${recording.play}`} recording={recording} />
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  );
}

function RecordingRow({ recording }: { recording: MatchLogRecording }) {
  const alliances = [recording.teams.slice(0, redStationCount), recording.teams.slice(redStationCount)];
  return (
    <tr>
      <td>
        <Link href={playLogHref(recording.key, recording.play)}>
          {recording.label}
          {recording.play > 1 && `（第 ${recording.play} 次）`}
        </Link>
      </td>
      <td>{formatStartedAt(recording.startedAtMs)}</td>
      <td>{formatMatchTime(recording.durationMs)}</td>
      {alliances.map((teams, alliance) => (
        <td key={alliance}>
          <span className="log-teams">
            {teams.map((team, index) =>
              team > 0 ? (
                <Link key={index} href={teamLogHref(team)}>
                  {team}
                </Link>
              ) : (
                <span key={index}>—</span>
              ),
            )}
          </span>
        </td>
      ))}
    </tr>
  );
}

function TeamLogs({ team }: { team: number }) {
  const { data, error } = useLoaded(() => getTeamLogs(team), String(team));
  return (
    <Card title={`隊伍 ${team} 的連線摘要`}>
      <ErrorText>{error}</ErrorText>
      {data && data.plays.length === 0 && <p>這支隊伍沒有比賽記錄。</p>}
      {data && data.plays.length > 0 && (
        <div className="table-wrap">
          <table className="log-table">
            <thead>
              <tr>
                <th>場次</th>
                <th>站位</th>
                <th>開始</th>
                <th>最低電壓</th>
                <th>最大往返</th>
                <th>遺失封包</th>
                <th>DS 斷線</th>
                <th>機器人斷線</th>
                <th>其他</th>
              </tr>
            </thead>
            <tbody>
              {data.plays.map((play) => (
                <TeamPlayRow key={`${play.key}/${play.play}`} play={play} />
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  );
}

function TeamPlayRow({ play }: { play: TeamPlay }) {
  const notes = [play.eStop && "E-stop", play.aStop && "A-stop", play.bypass && "Bypass"].filter(Boolean);
  const neverConnected = play.minBatteryVolts === 0;
  return (
    <tr>
      <td>
        <Link href={playLogHref(play.key, play.play)}>
          {play.label}
          {play.play > 1 && `（第 ${play.play} 次）`}
        </Link>
      </td>
      <td>{play.station}</td>
      <td>{formatStartedAt(play.startedAtMs)}</td>
      <td className={neverConnected || play.minBatteryVolts <= lowBatteryVolts ? "log-bad" : undefined}>
        {neverConnected ? "未連線" : `${play.minBatteryVolts.toFixed(1)} V`}
      </td>
      <td>{play.maxTripTimeMs} ms</td>
      <td>{play.missedPackets}</td>
      <td className={play.dsDrops > 0 ? "log-bad" : undefined}>{play.dsDrops}</td>
      <td className={play.robotDrops > 0 ? "log-bad" : undefined}>{play.robotDrops}</td>
      <td className={notes.length > 0 ? "log-bad" : undefined}>{notes.join("・") || "—"}</td>
    </tr>
  );
}
