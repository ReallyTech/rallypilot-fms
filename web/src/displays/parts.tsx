import { useLayoutEffect, useRef, useState, type CSSProperties } from "react";
import { TeamAvatar } from "./TeamAvatar";
import type { Ranking, Team } from "./data";

/** Hides itself until a logo exists, so the screen never shows a broken image. */
export function Logo({ square = false }: { square?: boolean }) {
  return (
    <img
      className={square ? "square-logo" : "wide-logo"}
      src={`/api/v1/event/logo/${square ? "square" : "wide"}`}
      alt=""
      onError={(event) => {
        event.currentTarget.style.visibility = "hidden";
      }}
    />
  );
}

export function TeamCard({ number, teams, rankings, rank: knownRank, pit, detailed = false }: {
  number: number;
  teams: Team[];
  rankings?: Ranking[];
  /** A rank already known, such as matchLoad's; it wins over rankings. */
  rank?: number;
  /** The team's pit address from Nexus, such as A1. */
  pit?: string;
  /** Adds what a game announcer reads out. */
  detailed?: boolean;
}) {
  if (number === 0) {
    return null;
  }
  const team = teams.find((candidate) => candidate.number === number);
  const ranking = rankings?.find((candidate) => candidate.team === number);
  const rank = knownRank ?? ranking?.rank;
  return (
    <div className="team-card">
      <TeamAvatar team={number} />
      <strong>{number}</strong>
      <MarqueeName className="team-name" text={team?.name ?? ""} />
      {detailed ? (
        <TeamDetails team={team} rank={rank} ranking={ranking} pit={pit} />
      ) : (
        rank !== undefined && <small>Rank {rank}</small>
      )}
    </div>
  );
}

/**
 * What a game announcer reads out when introducing a team, one fact per line.
 * A fact the event has no data for is left out rather than shown as a dash.
 */
function TeamDetails({ team, rank, ranking, pit }: { team?: Team; rank?: number; ranking?: Ranking; pit?: string }) {
  const hasPlayed = ranking !== undefined && ranking.played > 0;
  // A city often repeats its region, as in "Taichung City, Taichung", which only costs width.
  const region = team?.stateProv && !team.city?.startsWith(team.stateProv) ? team.stateProv : "";
  const location = [team?.city, region, team?.country].filter(Boolean).join(", ");
  const joined = (...parts: string[]) => parts.filter(Boolean).join(" · ");
  const facts = [
    team?.schoolName ?? "",
    location,
    team?.robotName ? `Robot: ${team.robotName}` : "",
    joined(
      team?.rookieYear ? `Rookie ${team.rookieYear}` : "",
      rank !== undefined ? `Rank ${rank}` : "",
      pit ? `Pit ${pit}` : "",
    ),
    hasPlayed
      ? joined(`W-L-T ${ranking.wins}-${ranking.losses}-${ranking.ties}`, `RS ${ranking.rankingScore.toFixed(2)}`)
      : "",
  ].filter(Boolean);
  return (
    <ul className="team-details">
      {facts.map((fact) => (
        <li key={fact} title={fact}>
          {fact}
        </li>
      ))}
    </ul>
  );
}

/** How fast a long name scrolls, in stage pixels per second. */
const marqueeSpeed = 70;
/** Each scroll takes this share of the cycle; the name rests at either end for the rest. */
const marqueeScrollShare = 0.3;
/** The shortest cycle, so a slightly long name still rests a second at each end. */
const marqueeMinSeconds = 5;

/**
 * A name that scrolls back and forth when it does not fit. It only stays on one line
 * where a style sheet says so, as the audience screen does; elsewhere it wraps.
 */
export function MarqueeName({ text, className }: { text: string; className: string }) {
  const box = useRef<HTMLDivElement>(null);
  const line = useRef<HTMLSpanElement>(null);
  const [overflow, setOverflow] = useState(0);

  useLayoutEffect(() => {
    const boxElement = box.current;
    const lineElement = line.current;
    if (!boxElement || !lineElement) return undefined;
    // A hidden screen measures zero; the observer measures again once it shows.
    const measure = () => setOverflow(Math.max(0, Math.ceil(lineElement.offsetWidth - boxElement.clientWidth)));
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(boxElement);
    observer.observe(lineElement);
    return () => observer.disconnect();
  }, [text]);

  const scrollSeconds = overflow / marqueeSpeed;
  const style =
    overflow > 0
      ? ({
          "--marquee-shift": `${-overflow}px`,
          "--marquee-time": `${Math.max(marqueeMinSeconds, scrollSeconds / marqueeScrollShare)}s`,
        } as CSSProperties)
      : undefined;
  return (
    <div className={`${className} marquee`} ref={box}>
      <span className={overflow > 0 ? "marquee-line scrolling" : "marquee-line"} ref={line} style={style}>
        {text}
      </span>
    </div>
  );
}
