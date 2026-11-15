import { useTeams, usePublic, useTicker } from "./data";
import { Logo, TeamCard } from "./parts";

interface Contest {
  setKey: string;
  round: number;
  lane: "upper" | "lower" | "final";
}

interface ContestState {
  setKey: string;
  redSeed: number;
  blueSeed: number;
  redWins: number;
  blueWins: number;
  winnerSeed: number;
}

interface Playoffs {
  bracket?: { contests: Contest[] };
  resolution?: { contests: ContestState[]; championSeed: number };
}

const noPlayoffs: Playoffs = {};
const noAlliances = { alliances: [] as { seed: number; picks: number[]; backups: number[] | null }[] };

const rotateSeconds = 15;
const laneOrder: Contest["lane"][] = ["upper", "lower", "final"];
const laneTitles = { upper: "Upper bracket", lower: "Lower bracket", final: "Finals" };

function SeedRow({ seed, wins, won }: { seed: number; wins: number; won: boolean }) {
  return (
    <div className={won ? "bracket-seed winner" : "bracket-seed"}>
      <span>{seed ? `Alliance ${seed}` : "TBD"}</span>
      {seed > 0 && <b>{wins}</b>}
    </div>
  );
}

function BracketLanes({ playoffs }: { playoffs: Playoffs }) {
  const contests = playoffs.bracket?.contests ?? [];
  const states = new Map((playoffs.resolution?.contests ?? []).map((state) => [state.setKey, state]));
  return (
    <div className="bracket-lanes">
      {laneOrder.map((lane) => {
        const inLane = contests.filter((contest) => contest.lane === lane);
        if (inLane.length === 0) {
          return null;
        }
        const rounds = [...new Set(inLane.map((contest) => contest.round))].sort((first, second) => first - second);
        return (
          <section key={lane} className="bracket-lane" data-in>
            <h2>{laneTitles[lane]}</h2>
            <div className="bracket-rounds">
              {rounds.map((round) => (
                <div key={round} className="bracket-round">
                  {inLane.filter((contest) => contest.round === round).map((contest) => {
                    const state = states.get(contest.setKey);
                    return (
                      <div key={contest.setKey} className="bracket-contest">
                        <small>{contest.setKey.toUpperCase()}</small>
                        <SeedRow seed={state?.redSeed ?? 0} wins={state?.redWins ?? 0}
                          won={Boolean(state?.winnerSeed) && state?.winnerSeed === state?.redSeed} />
                        <SeedRow seed={state?.blueSeed ?? 0} wins={state?.blueWins ?? 0}
                          won={Boolean(state?.winnerSeed) && state?.winnerSeed === state?.blueSeed} />
                      </div>
                    );
                  })}
                </div>
              ))}
            </div>
          </section>
        );
      })}
    </div>
  );
}

/** Rotates between the bracket's progress and who is on each alliance. */
export function usePlayoffsView() {
  const playoffs = usePublic("/api/v1/playoffs", noPlayoffs);
  const { alliances } = usePublic("/api/v1/alliances", noAlliances);
  const teams = useTeams();
  const showBracket = useTicker(rotateSeconds) % 2 === 0;
  const champion = playoffs.resolution?.championSeed;
  const title = `Playoffs${champion ? ` · Champion: Alliance ${champion}` : ""}`;
  const body = showBracket ? (
    <BracketLanes playoffs={playoffs} />
  ) : (
        <div className="alliance-grid">
          {alliances.map((alliance) => (
            <section key={alliance.seed} data-in>
              <h2>Alliance {alliance.seed}</h2>
              {[...alliance.picks, ...(alliance.backups ?? [])].map((team) => (
                <TeamCard key={team} number={team} teams={teams} />
              ))}
            </section>
          ))}
        </div>
  );
  return { title, body };
}

export function BracketScreen() {
  const { title, body } = usePlayoffsView();
  return (
    <div className="screen-panel">
      <Logo />
      <h1>{title}</h1>
      {body}
    </div>
  );
}
