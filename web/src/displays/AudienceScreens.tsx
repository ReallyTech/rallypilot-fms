import { useField, type AllianceName } from "../field";
import { BracketScreen } from "./BracketScreen";
import { formatClock, sideTeams, usePublic, useRankings, useSchedule, useSecondsUntil, useTeams } from "./data";
import { MatchBar } from "./MatchBar";
import { RankingsScreen } from "./ListScreens";
import { Logo, TeamCard } from "./parts";

export function LogoScreen() {
  return (
    <div className="screen-center">
      <Logo />
    </div>
  );
}

function PreviewScreen({ sides }: { sides: readonly AllianceName[] }) {
  const { match } = useField();
  const teams = useTeams();
  const rankings = useRankings();
  const schedule = useSchedule();
  const scheduled = schedule.find((candidate) => candidate.key === match?.match?.key);
  const lineup = match?.match?.teams ?? [];
  const isPlayoff = scheduled?.type === "playoff";

  return (
    <div className="screen-panel">
      <Logo />
      <h1>{match?.match?.key.toUpperCase() ?? "Next match"}</h1>
      <div className="alliances">
        {sides.map((side) => (
          <section className={side} key={side}>
            <h2>
              {side.toUpperCase()} ALLIANCE
              {isPlayoff && ` ${(side === "red" ? scheduled?.redSeed : scheduled?.blueSeed) ?? ""}`}
            </h2>
            {sideTeams(lineup, side).map((team, station) => (
              <TeamCard key={station} number={team} teams={teams} rankings={isPlayoff ? undefined : rankings} />
            ))}
          </section>
        ))}
      </div>
    </div>
  );
}

interface ResultSide {
  score: number;
  foulPoints: number;
  rankingPoints: number;
}

interface PostedResult {
  match?: { type: string; winner?: string; tiebreakReason?: string };
  result?: { score?: { cards?: Record<string, string> } };
  totals?: Record<AllianceName, ResultSide>;
  rankChanges?: { team: number; before: number; after: number }[];
}

const noResult: PostedResult = {};

function ResultsScreen({ sides }: { sides: readonly AllianceName[] }) {
  const { presentation } = useField();
  const key = presentation?.resultMatchKey;
  const posted = usePublic(key ? `/api/v1/displays/results/${encodeURIComponent(key)}` : null, noResult);
  const cards = Object.entries(posted.result?.score?.cards ?? {});
  const isQualification = posted.match?.type === "qualification";

  return (
    <div className="screen-panel">
      <Logo />
      <h1>Results · {key?.toUpperCase()}</h1>
      <div className="alliances result-reveal">
        {sides.map((side) => (
          <section className={side} key={side}>
            <h2>
              {side.toUpperCase()} {posted.match?.winner === side && "· WINNER"}
            </h2>
            <strong className="result-score">{posted.totals?.[side].score ?? "—"}</strong>
            <p>
              Foul points: {posted.totals?.[side].foulPoints ?? "—"}
              {isQualification && ` · RP: ${posted.totals?.[side].rankingPoints ?? "—"}`}
            </p>
          </section>
        ))}
      </div>
      {posted.match?.tiebreakReason && <p>Tiebreaker: {posted.match.tiebreakReason.replaceAll("_", " ")}</p>}
      {isQualification && posted.rankChanges && posted.rankChanges.length > 0 && (
        <p>
          Rank changes:{" "}
          {posted.rankChanges.map((change) => `${change.team}: ${change.before} → ${change.after}`).join(" · ")}
        </p>
      )}
      {cards.length > 0 && <p>Cards: {cards.map(([team, card]) => `${team}: ${card}`).join(" · ")}</p>}
    </div>
  );
}

const noSelection = {
  alliances: [] as { seed: number; picks: number[] }[],
  currentSeed: 0,
  available: [] as { team: number; rank: number; declined: boolean }[],
  timerEndsAtMs: 0,
};

/** People on stage are watching this, so it follows picks closely. */
const selectionRefreshMs = 1000;

function AllianceSelectionScreen() {
  const { snapshot } = useField();
  const selection = usePublic("/api/v1/alliance-selection", noSelection, selectionRefreshMs);
  const remaining = useSecondsUntil(selection.timerEndsAtMs || undefined, snapshot);
  return (
    <div className="screen-panel selection-screen">
      <Logo />
      <h1>Alliance selection</h1>
      <div className="selection-grid">
        {selection.alliances.map((alliance) => (
          <section key={alliance.seed} className={alliance.seed === selection.currentSeed ? "on-clock" : undefined}>
            <h2>Alliance {alliance.seed}</h2>
            <p>{alliance.picks.join(" · ")}</p>
          </section>
        ))}
      </div>
      {selection.currentSeed > 0 && (
        <p className="selection-status">
          Alliance {selection.currentSeed} picking{selection.timerEndsAtMs > 0 && ` · ${formatClock(remaining)}`}
        </p>
      )}
      <p className="selection-available">
        Available:{" "}
        {selection.available
          .filter((candidate) => !candidate.declined)
          .map((candidate) => candidate.team)
          .join(" · ")}
      </p>
    </div>
  );
}

function BreakScreen() {
  const { snapshot, presentation } = useField();
  const remaining = useSecondsUntil(presentation?.break?.endsAtMs, snapshot);
  const nextKey = presentation?.break?.nextMatchKey;
  return (
    <div className="screen-center solid">
      <h1>{presentation?.break?.label || "Break"}</h1>
      <strong className="big-number">{formatClock(remaining)}</strong>
      {nextKey && <p>Next: {nextKey.toUpperCase()}</p>}
    </div>
  );
}

const noAwards = { awards: [] as { key: string; name: string; team: number; person: string }[] };

function AwardsScreen() {
  const { presentation } = useField();
  const { awards } = usePublic("/api/v1/awards", noAwards);
  const teams = useTeams();
  const award = awards.find((candidate) => candidate.key === presentation?.award.key);
  return (
    <div className="screen-center solid">
      <h1>{award?.name || "Awards"}</h1>
      {presentation?.award.revealed && award && (
        <div className="award-winner">
          {award.team > 0 && <TeamCard number={award.team} teams={teams} />}
          {award.person && <p>{award.person}</p>}
        </div>
      )}
    </div>
  );
}

function MessageScreen() {
  const { presentation } = useField();
  return (
    <div className="screen-center solid">
      <h1>{presentation?.message.title}</h1>
      <p>{presentation?.message.subtitle}</p>
    </div>
  );
}

/** The audience display: one operator choice changes what every audience screen shows. */
export function AudienceScreen({ sides }: { sides: readonly AllianceName[] }) {
  const { presentation } = useField();
  switch (presentation?.audience) {
    case "logo":
      return <LogoScreen />;
    case "preview":
      return <PreviewScreen sides={sides} />;
    case "match":
      return <MatchBar sides={sides} />;
    case "results":
      return <ResultsScreen sides={sides} />;
    case "bracket":
      return <BracketScreen />;
    case "rankings":
      return <RankingsScreen />;
    case "alliance_selection":
      return <AllianceSelectionScreen />;
    case "break":
      return <BreakScreen />;
    case "message":
      return <MessageScreen />;
    case "awards":
      return <AwardsScreen />;
    default:
      return null;
  }
}
