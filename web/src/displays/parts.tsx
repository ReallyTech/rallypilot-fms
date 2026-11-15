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

export function TeamCard({ number, teams, rankings, rank: knownRank, detailed = false }: {
  number: number;
  teams: Team[];
  rankings?: Ranking[];
  /** A rank already known, such as matchLoad's; it wins over rankings. */
  rank?: number;
  /** Adds what a game announcer reads out. */
  detailed?: boolean;
}) {
  if (number === 0) {
    return null;
  }
  const team = teams.find((candidate) => candidate.number === number);
  const rank = knownRank ?? rankings?.find((candidate) => candidate.team === number)?.rank;
  return (
    <div className="team-card">
      <TeamAvatar team={number} />
      <strong>{number}</strong>
      <span>{team?.name}</span>
      {(detailed || rank !== undefined) && (
        <small>
          {detailed && `${team?.schoolName ?? ""} · Rookie ${team?.rookieYear || "—"} · `}
          {rank !== undefined && `Rank ${rank}`}
        </small>
      )}
    </div>
  );
}
