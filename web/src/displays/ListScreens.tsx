import { useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { useField } from "../field";
import { useNexus, useRankingColumns, useRankings, useSchedule, useTeams, type ScheduledMatch } from "./data";
import { TeamCard } from "./parts";
import { PitFrame, type PitChip } from "./PitFrame";
import { stationTeams, useMatchLoad, useScorePosted } from "./topics";

/** How fast an overlong rankings table scrolls, in stage pixels per second. */
const rankingsScrollSpeed = 45;
/** Share of each loop spent scrolling; the rest holds with first place at the top. Matches @keyframes rankings-scroll. */
const rankingsScrollShare = 0.85;
/** The shortest loop, so a table barely too long still scrolls slowly enough to read. */
const rankingsMinLoopSeconds = 10;
/** Rows that slide in when the screen appears; the rest are below the fold. */
const rankingsEnteringRows = 14;
const rankingDecimals = 2;
const queueLength = 5;
/** Matches after the one on the field whose teams should be in the queue line. */
const queueNowCount = 2;
/** The first rows get more height; the rest are further off. */
const queueTallRows = 3;
const announcerLength = 2;
const millisecondsPerSecond = 1000;

/**
 * Fixed column widths shared by the header and the scrolling body, which are separate
 * tables so the header stays put. The tiebreak columns split what the others leave.
 */
function RankingsColumns({ tiebreaks }: { tiebreaks: number }) {
  const fixed = { rank: 9, team: 12, score: 12, record: 15, played: 11 };
  const left = 100 - Object.values(fixed).reduce((sum, width) => sum + width, 0);
  const tiebreak = tiebreaks > 0 ? left / tiebreaks : 0;
  const widths = [fixed.rank, fixed.team, fixed.score, ...Array(tiebreaks).fill(tiebreak), fixed.record, fixed.played];
  if (tiebreaks === 0) widths[widths.length - 1] += left;
  return (
    <colgroup>
      {widths.map((width, index) => (
        <col key={index} style={{ width: `${width}%` }} />
      ))}
    </colgroup>
  );
}

/**
 * The qualification standings with every criterion the game manual sorts by: ranking
 * score, then the season's tiebreaks. A table taller than the screen scrolls up in a
 * loop instead of turning pages, holding with first place at the top each time round.
 */
export function RankingsTable({ sortLabels = false }: { sortLabels?: boolean }) {
  const rankings = useRankings();
  const columns = useRankingColumns();
  const viewport = useRef<HTMLDivElement>(null);
  const firstCopy = useRef<HTMLTableSectionElement>(null);
  const [loopDistance, setLoopDistance] = useState(0);

  useLayoutEffect(() => {
    const viewportElement = viewport.current;
    const rowsElement = firstCopy.current;
    if (!viewportElement || !rowsElement) return undefined;
    // A hidden screen measures zero; the observer measures again once it shows.
    const measure = () =>
      setLoopDistance(rowsElement.offsetHeight > viewportElement.clientHeight ? rowsElement.offsetHeight : 0);
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(viewportElement);
    observer.observe(rowsElement);
    return () => observer.disconnect();
  }, [rankings.length, columns.length]);

  const rows = (entering: boolean) =>
    rankings.map((ranking, index) => (
      <tr key={ranking.team} data-in={entering && index < rankingsEnteringRows ? "" : undefined}>
        <td className="rank">{ranking.rank}</td>
        <td className="team">{ranking.team}</td>
        <td className="score">
          <span>{ranking.rankingScore.toFixed(rankingDecimals)}</span>
        </td>
        {columns.map((column) => (
          <td key={column.key} className="tiebreak">
            {(ranking.averages?.[column.key] ?? 0).toFixed(rankingDecimals)}
          </td>
        ))}
        <td className="record">
          <b>{ranking.wins}</b>-<em>{ranking.losses}</em>-{ranking.ties}
        </td>
        <td className="played">{ranking.played}</td>
      </tr>
    ));
  const scrolling = loopDistance > 0;
  const loopSeconds = Math.max(rankingsMinLoopSeconds, loopDistance / rankingsScrollSpeed / rankingsScrollShare);
  const scrollStyle = scrolling
    ? ({ "--scroll-distance": `${-loopDistance}px`, "--scroll-time": `${loopSeconds}s` } as CSSProperties)
    : undefined;
  return (
    <div className="rankings">
      <table>
        <RankingsColumns tiebreaks={columns.length} />
        <thead>
          <tr data-in>
            <th>Rank</th>
            <th>Team</th>
            <th className="score">
              RS{sortLabels && <small>Sort 1</small>}
            </th>
            {columns.map((column, index) => (
              <th key={column.key} title={column.label}>
                {column.short}
                {sortLabels && <small>Tiebreak {index + 1}</small>}
              </th>
            ))}
            <th>W-L-T</th>
            <th>Played</th>
          </tr>
        </thead>
      </table>
      <div className={scrolling ? "rankings-scroll scrolling" : "rankings-scroll"} ref={viewport}>
        <table className="rankings-body" style={scrollStyle}>
          <RankingsColumns tiebreaks={columns.length} />
          <tbody ref={firstCopy}>{rows(true)}</tbody>
          {/* A second copy follows the first, so the loop starts over without a jump. */}
          {scrolling && <tbody aria-hidden>{rows(false)}</tbody>}
        </table>
      </div>
    </div>
  );
}

/** The last qualification match whose result is out, which the rankings include. */
function lastPostedQualification(schedule: ScheduledMatch[]): ScheduledMatch | undefined {
  return schedule
    .filter((match) => match.type === "qualification" && match.winner)
    .reduce<ScheduledMatch | undefined>((latest, match) => (!latest || match.number > latest.number ? match : latest), undefined);
}

/** Rankings for a pit screen. */
export function RankingsScreen() {
  const schedule = useSchedule();
  const rankings = useRankings();
  const columns = useRankingColumns();
  const posted = lastPostedQualification(schedule);
  const next = upcoming(schedule, undefined)[0];
  const lines: ReactNode[] = [
    posted && (
      <>
        Rankings include results up to <b>{posted.key.toUpperCase()}</b>
      </>
    ),
    next && (
      <>
        Next match <b>{next.key.toUpperCase()}</b>
        {next.scheduledTime > 0 && (
          <>
            {" "}
            at <b>{shortTime(next.scheduledTime)}</b>
          </>
        )}
      </>
    ),
    <>
      Sort order: <b>RS</b>
      {columns.map((column) => ` → ${column.short}`).join("")}
    </>,
    rankings.length > 0 && (
      <>
        <b>{rankings.length}</b> teams ranked
      </>
    ),
  ].filter(Boolean);
  const chip: PitChip | undefined = posted && { tone: "good", text: `Updated after ${posted.key.toUpperCase()}` };
  return (
    <PitFrame title="Rankings" phase="Qualifications" chip={chip} lines={lines}>
      <div className="pit-rankings">
        <RankingsTable sortLabels />
      </div>
    </PitFrame>
  );
}

/** The match on the field, then those still to play, skipping spare playoff matches. */
function upcoming(schedule: ScheduledMatch[], currentKey: string | undefined): ScheduledMatch[] {
  return schedule.filter((candidate) => !candidate.hidden && (!candidate.winner || candidate.key === currentKey))
    .sort((first, second) => Number(second.key === currentKey) - Number(first.key === currentKey));
}

/** A pit screen only needs the hour and minute. */
function shortTime(scheduledTime: number): string {
  return scheduledTime
    ? new Date(scheduledTime * millisecondsPerSecond).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false })
    : "";
}

const matchPhases: Record<string, string> = {
  practice: "Practice",
  qualification: "Qualifications",
  playoff: "Playoffs",
};

/** Tells queueing teams whether the event is early, late or on time, in Cheesy Arena's words. */
function scheduleNotice(minutesLate: number | null): PitChip | undefined {
  if (minutesLate === null) return undefined;
  if (minutesLate > 0) return { tone: "warn", text: `Event is running ${minutesLate} minutes late` };
  if (minutesLate < 0) return { tone: "good", text: `Event is running ${-minutesLate} minutes early` };
  return { tone: "good", text: "Event is running on schedule" };
}

const stationNames = ["R1", "R2", "R3", "B1", "B2", "B3"];

function QueueSlot({ team, station, surrogate, pit }: { team: number; station: number; surrogate: boolean; pit?: string }) {
  return (
    <div className="queue-slot">
      <small>
        {stationNames[station]}
        {pit && ` · PIT ${pit}`}
      </small>
      <strong>{team || "—"}</strong>
      {surrogate && <span className="queue-tag">SURROGATE</span>}
    </div>
  );
}

type QueueStatus = "field" | "queue" | "later";

const queueStatusText: Record<QueueStatus, string> = { field: "On field", queue: "Queue now", later: "Later" };

/** Nexus's statuses, as the row's colour and a label short enough for the chip. */
const nexusQueueStatus: Record<string, QueueStatus> = {
  "On field": "field",
  "On deck": "queue",
  "Now queuing": "queue",
  "Queuing soon": "later",
};
const nexusStatusText: Record<string, string> = {
  "On field": "On field",
  "On deck": "On deck",
  "Now queuing": "Queue now",
  "Queuing soon": "Soon",
};

export function QueueingScreen() {
  const { match } = useField();
  const schedule = useSchedule();
  const nexus = useNexus();
  const currentKey = match?.match?.key;
  const rows = upcoming(schedule, currentKey).slice(0, queueLength);
  const firstQueued = rows[0]?.key === currentKey ? 1 : 0;
  // Nexus's queuing status wins when the event queues with it.
  const status = (index: number): QueueStatus =>
    nexusQueueStatus[nexus.queue[rows[index].key]?.status ?? ""] ??
    (index < firstQueued ? "field" : index < firstQueued + queueNowCount ? "queue" : "later");
  const statusText = (index: number) =>
    nexusStatusText[nexus.queue[rows[index].key]?.status ?? ""] ?? queueStatusText[status(index)];
  const queueTime = (row: ScheduledMatch) => {
    const estimated = nexus.queue[row.key]?.estimatedQueueTime;
    return estimated ? `~${shortTime(Math.floor(estimated / 1000))}` : shortTime(row.scheduledTime);
  };
  const queueNow = rows.slice(firstQueued, firstQueued + queueNowCount).map((row) => row.key.toUpperCase());
  const notice = scheduleNotice(match?.schedule?.latenessKnown ? (match.schedule.minutesLate ?? 0) : null);
  const qualificationsLeft = schedule.filter((row) => row.type === "qualification" && !row.winner).length;
  const lines: ReactNode[] = [
    queueNow.length > 0 && (
      <>
        <b>Queue now:</b> teams in {queueNow.join(" and ")} report to the queue line
      </>
    ),
    notice?.text,
    rows[0]?.type === "qualification" && qualificationsLeft > 0 && (
      <>
        <b>{qualificationsLeft}</b> qualification matches left
      </>
    ),
  ].filter(Boolean);
  return (
    <PitFrame title="Match Queue" phase={matchPhases[rows[0]?.type ?? ""]} chip={notice} lines={lines}>
      <div className="pit-queue">
        {rows.map((row, index) => (
          <section key={row.key} className={`queue-match ${status(index)}${index >= queueTallRows ? " small" : ""}`}>
            <div className="queue-label">
              <span className="queue-key">{row.key.toUpperCase()}</span>
              <div className="queue-meta">
                <span>{queueTime(row)}</span>
                <span className="queue-status">{statusText(index)}</span>
              </div>
            </div>
            {[0, 3].map((first) => (
              <div key={first} className={first === 0 ? "queue-alliance red-side" : "queue-alliance blue-side"}>
                {row.teams.slice(first, first + 3).map((team, offset) => (
                  <QueueSlot
                    key={first + offset}
                    team={team}
                    station={first + offset}
                    surrogate={Boolean(row.surrogates?.[first + offset])}
                    pit={nexus.pits[String(team)]}
                  />
                ))}
              </div>
            ))}
          </section>
        ))}
      </div>
    </PitFrame>
  );
}

/**
 * For the game announcer: the match on the field from matchLoad, which already
 * carries every team's record and rank, then the next match and the latest
 * result. Only the next match needs the polled schedule and team lists.
 */
/** Six team cards in station order, split into the red and the blue alliance. */
function AnnouncerMatch({
  matchKey,
  scheduledTime,
  status,
  cards,
}: {
  matchKey: string;
  scheduledTime: number;
  status: "field" | "next" | "later";
  cards: ReactNode[];
}) {
  const statusText = { field: "On field", next: "Up next", later: "Later" };
  return (
    <section className={`announcer-match ${status}`}>
      <header className="announcer-match-head">
        <span className="announcer-key">{matchKey.toUpperCase()}</span>
        <span className="announcer-time">{shortTime(scheduledTime)}</span>
        <span className="announcer-status">{statusText[status]}</span>
      </header>
      <div className="announcer-alliances">
        <div className="announcer-alliance red-side">{cards.slice(0, 3)}</div>
        <div className="announcer-alliance blue-side">{cards.slice(3, 6)}</div>
      </div>
    </section>
  );
}

export function AnnouncerScreen() {
  const loaded = useMatchLoad();
  const latest = useScorePosted();
  const schedule = useSchedule();
  const listedTeams = useTeams();
  const rankings = useRankings();
  const nexus = useNexus();
  const onField = loaded?.match;
  const onFieldTeams = stationTeams(loaded);
  const comingUp = upcoming(schedule, onField?.key).filter((candidate) => candidate.key !== onField?.key);
  const scheduledTime = (key: string) => schedule.find((candidate) => candidate.key === key)?.scheduledTime ?? 0;
  const next = comingUp[0];
  const lines: ReactNode[] = [
    latest && (
      <>
        Latest result: <b>{latest.match.key.toUpperCase()}</b> · Red <b>{latest.totals.red.score}</b> : Blue{" "}
        <b>{latest.totals.blue.score}</b>
      </>
    ),
    next && (
      <>
        Up next: <b>{next.key.toUpperCase()}</b>
        {next.scheduledTime > 0 && (
          <>
            {" "}
            at <b>{shortTime(next.scheduledTime)}</b>
          </>
        )}
      </>
    ),
  ].filter(Boolean);
  const chip: PitChip | undefined = onField ? { tone: "good", text: `On field: ${onField.key.toUpperCase()}` } : undefined;
  return (
    <PitFrame title="Field & Up Next" phase={matchPhases[onField?.type ?? next?.type ?? ""]} chip={chip} lines={lines}>
      <div className="pit-announcer">
        {onField && (
          <AnnouncerMatch
            matchKey={onField.key}
            scheduledTime={scheduledTime(onField.key)}
            status="field"
            cards={loaded.stations.map((station) => (
              <TeamCard
                key={station.station}
                number={station.team?.number ?? 0}
                teams={onFieldTeams}
                rankings={rankings}
                rank={station.rank || undefined}
                pit={nexus.pits[String(station.team?.number ?? 0)]}
                detailed
              />
            ))}
          />
        )}
        {comingUp.slice(0, onField ? announcerLength - 1 : announcerLength).map((candidate, index) => (
          <AnnouncerMatch
            key={candidate.key}
            matchKey={candidate.key}
            scheduledTime={candidate.scheduledTime}
            status={index === 0 ? "next" : "later"}
            cards={candidate.teams.map((team, station) => (
              <TeamCard
                key={station}
                number={team}
                teams={listedTeams}
                rankings={rankings}
                pit={nexus.pits[String(team)]}
                detailed
              />
            ))}
          />
        ))}
      </div>
    </PitFrame>
  );
}
