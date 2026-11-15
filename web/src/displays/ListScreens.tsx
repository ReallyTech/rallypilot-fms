import { useField } from "../field";
import { useRankings, useSchedule, useTeams, useTicker, type Ranking, type ScheduledMatch, type Team } from "./data";
import { Logo, TeamCard } from "./parts";
import { stationTeams, useMatchLoad, useScorePosted } from "./topics";

const rankingsPerPage = 12;
const pageSeconds = 15;
const queueLength = 5;
const announcerLength = 2;
const millisecondsPerSecond = 1000;

/** One page of the rankings, turning by itself so a screen needs no attention. */
export function useRankingsPage() {
  const rankings = useRankings();
  const teams = useTeams();
  const ticks = useTicker(pageSeconds);
  const pages = Math.max(1, Math.ceil(rankings.length / rankingsPerPage));
  const start = (ticks % pages) * rankingsPerPage;
  return { rows: rankings.slice(start, start + rankingsPerPage), page: (ticks % pages) + 1, pages, teams };
}

export function RankingsTable({ rows, teams }: { rows: Ranking[]; teams: Team[] }) {
  return (
      <table>
        <thead>
          <tr data-in>
            <th>Rank</th>
            <th>Team</th>
            <th>Name</th>
            <th>RS</th>
            <th>W-L-T</th>
            <th>Played</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((ranking) => (
            <tr key={ranking.team} data-in>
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
  );
}

/** Rankings for a pit screen. */
export function RankingsScreen() {
  const { rows, page, pages, teams } = useRankingsPage();
  return (
    <div className="screen-panel">
      <Logo />
      <h1>Rankings{pages > 1 && ` · ${page} / ${pages}`}</h1>
      <RankingsTable rows={rows} teams={teams} />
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

/**
 * For the game announcer: the match on the field from matchLoad, which already
 * carries every team's record and rank, then the next match and the latest
 * result. Only the next match needs the polled schedule and team lists.
 */
export function AnnouncerScreen() {
  const loaded = useMatchLoad();
  const latest = useScorePosted();
  const schedule = useSchedule();
  const listedTeams = useTeams();
  const rankings = useRankings();
  const onField = loaded?.match;
  const onFieldTeams = stationTeams(loaded);
  const comingUp = upcoming(schedule, onField?.key).filter((candidate) => candidate.key !== onField?.key);
  const scheduledTime = (key: string) => schedule.find((candidate) => candidate.key === key)?.scheduledTime ?? 0;
  return (
    <div className="screen-panel announcer-screen">
      <h1>Field &amp; up next</h1>
      {onField && (
        <section className="on-field">
          <h2>{onField.key.toUpperCase()} {matchTime(scheduledTime(onField.key))}</h2>
          <div className="team-row">
            {loaded.stations.map((station) => (
              <TeamCard
                key={station.station}
                number={station.team?.number ?? 0}
                teams={onFieldTeams}
                rank={station.rank || undefined}
                detailed
              />
            ))}
          </div>
        </section>
      )}
      {comingUp.slice(0, onField ? announcerLength - 1 : announcerLength).map((candidate) => (
        <section className="queue-row" key={candidate.key}>
          <h2>{candidate.key.toUpperCase()} {matchTime(candidate.scheduledTime)}</h2>
          <div className="team-row">
            {candidate.teams.map((team, station) => (
              <TeamCard key={station} number={team} teams={listedTeams} rankings={rankings} detailed />
            ))}
          </div>
        </section>
      ))}
      {latest && (
        <p>
          Latest result: {latest.match.key.toUpperCase()} · Red {latest.totals.red.score} : Blue{" "}
          {latest.totals.blue.score}
        </p>
      )}
    </div>
  );
}
