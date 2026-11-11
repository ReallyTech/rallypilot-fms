import { useField } from "../field";
import { usePublic, useRankings, useSchedule, useTeams, useTicker, type ScheduledMatch } from "./data";
import { Logo, TeamCard } from "./parts";

const rankingsPerPage = 12;
const pageSeconds = 15;
const queueLength = 5;
const announcerLength = 2;
const millisecondsPerSecond = 1000;

/** Rankings, paging by itself, so a pit screen needs no attention. */
export function RankingsScreen() {
  const rankings = useRankings();
  const teams = useTeams();
  const ticks = useTicker(pageSeconds);
  const pages = Math.max(1, Math.ceil(rankings.length / rankingsPerPage));
  const start = (ticks % pages) * rankingsPerPage;
  return (
    <div className="screen-panel">
      <Logo />
      <h1>Rankings{pages > 1 && ` · ${(ticks % pages) + 1} / ${pages}`}</h1>
      <table>
        <thead>
          <tr>
            <th>Rank</th>
            <th>Team</th>
            <th>Name</th>
            <th>RS</th>
            <th>W-L-T</th>
            <th>Played</th>
          </tr>
        </thead>
        <tbody>
          {rankings.slice(start, start + rankingsPerPage).map((ranking) => (
            <tr key={ranking.team}>
              <td>{ranking.rank}</td>
              <td>{ranking.team}</td>
              <td>{teams.find((team) => team.number === ranking.team)?.name}</td>
              <td>{ranking.rankingScore.toFixed(2)}</td>
              <td>{ranking.wins}-{ranking.losses}-{ranking.ties}</td>
              <td>{ranking.played}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** The match on the field, then those still to play, skipping spare playoff matches. */
function upcoming(schedule: ScheduledMatch[], currentKey: string | undefined): ScheduledMatch[] {
  return schedule.filter((candidate) => !candidate.hidden && (!candidate.winner || candidate.key === currentKey))
    .sort((first, second) => Number(second.key === currentKey) - Number(first.key === currentKey));
}

function matchTime(scheduledTime: number): string {
  return scheduledTime ? new Date(scheduledTime * millisecondsPerSecond).toLocaleTimeString() : "";
}

/** Tells queueing teams whether the event is early, late or on time, in Cheesy Arena's words. */
function ScheduleNotice({ minutesLate }: { minutesLate: number | null }) {
  if (minutesLate === null) return null;
  const text =
    minutesLate > 0
      ? `Event is running ${minutesLate} minutes late`
      : minutesLate < 0
        ? `Event is running ${-minutesLate} minutes early`
        : "Event is running on schedule";
  return <p className="schedule-notice">{text}</p>;
}

export function QueueingScreen() {
  const { match } = useField();
  const schedule = useSchedule();
  const teams = useTeams();
  const currentKey = match?.match?.key;
  return (
    <div className="screen-panel">
      <Logo />
      <h1>Match queue</h1>
      <ScheduleNotice minutesLate={match?.schedule?.latenessKnown ? (match.schedule.minutesLate ?? 0) : null} />
      {upcoming(schedule, currentKey).slice(0, queueLength).map((candidate) => (
        <section className={candidate.key === currentKey ? "on-field" : "queue-row"} key={candidate.key}>
          <h2>{candidate.key.toUpperCase()} {matchTime(candidate.scheduledTime)}</h2>
          <div className="team-row">
            {candidate.teams.map((team, station) => (
              <TeamCard key={station} number={team} teams={teams} />
            ))}
          </div>
        </section>
      ))}
    </div>
  );
}

const noLatest = {
  match: undefined as { key: string } | undefined,
  totals: undefined as { red: { score: number }; blue: { score: number } } | undefined,
};

export function AnnouncerScreen() {
  const { match, presentation } = useField();
  const schedule = useSchedule();
  const teams = useTeams();
  const rankings = useRankings();
  const currentKey = match?.match?.key;
  const latestKey = presentation?.resultMatchKey;
  const latest = usePublic(latestKey ? `/api/v1/displays/results/${encodeURIComponent(latestKey)}` : null, noLatest);
  return (
    <div className="screen-panel announcer-screen">
      <h1>Field &amp; up next</h1>
      {upcoming(schedule, currentKey).slice(0, announcerLength).map((candidate) => (
        <section className={candidate.key === currentKey ? "on-field" : "queue-row"} key={candidate.key}>
          <h2>{candidate.key.toUpperCase()} {matchTime(candidate.scheduledTime)}</h2>
          <div className="team-row">
            {candidate.teams.map((team, station) => (
              <TeamCard key={station} number={team} teams={teams} rankings={rankings} detailed />
            ))}
          </div>
        </section>
      ))}
      {latest.totals && (
        <p>
          Latest result: {latestKey?.toUpperCase()} · Red {latest.totals.red.score} : Blue {latest.totals.blue.score}
        </p>
      )}
    </div>
  );
}
