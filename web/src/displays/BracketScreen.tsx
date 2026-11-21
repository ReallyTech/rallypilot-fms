import type { CSSProperties, ReactNode } from "react";
import { useSchedule, usePublic, useTicker } from "./data";
import { PitFrame, type PitChip } from "./PitFrame";
import { useMatchLoad } from "./topics";

interface ContestSource {
  kind: "seed" | "winner" | "loser";
  seed?: number;
  setKey?: string;
}

interface Contest {
  setKey: string;
  label: string;
  round: number;
  lane: "upper" | "lower" | "final";
  winsRequired: number;
  sourceA: ContestSource;
  sourceB: ContestSource;
}

interface ContestState {
  setKey: string;
  redSeed: number;
  blueSeed: number;
  redWins: number;
  blueWins: number;
  winnerSeed: number;
  loserSeed?: number;
  complete?: boolean;
}

interface Playoffs {
  bracket?: { contests: Contest[] };
  resolution?: { contests: ContestState[]; championSeed: number };
}

const noPlayoffs: Playoffs = {};
const noAlliances = { alliances: [] as { seed: number; picks: number[]; backups: number[] | null }[] };

const rotateSeconds = 15;
type Alliance = (typeof noAlliances)["alliances"][number];

/** The final's own label is the operator's word for it; pit screens are in English. */
function contestName(contest: Contest): string {
  return contest.lane === "final" ? "Finals" : contest.label;
}

/** An alliance is out once it loses a contest whose loser has nowhere left to go. */
function eliminatedSeeds(contests: Contest[], states: Map<string, ContestState>): Set<number> {
  const droppedTo = new Set(
    contests.flatMap((contest) => [contest.sourceA, contest.sourceB])
      .filter((source) => source.kind === "loser")
      .map((source) => source.setKey),
  );
  const out = new Set<number>();
  for (const contest of contests) {
    const state = states.get(contest.setKey);
    if (state?.complete && state.loserSeed && !droppedTo.has(contest.setKey)) {
      out.add(state.loserSeed);
    }
  }
  return out;
}

/** The playoff contest on the field, from the loaded match and the schedule. */
function useLiveSetKey(): string | undefined {
  const loaded = useMatchLoad();
  const schedule = useSchedule();
  const key = loaded?.match?.key;
  return key ? schedule.find((match) => match.key === key)?.setKey : undefined;
}

function PitSeedRow({
  seed,
  wins,
  state,
  source,
  alliances,
  labels,
  captainOnly,
}: {
  seed: number;
  wins: number;
  state: "win" | "lose" | "";
  source: ContestSource;
  alliances: Alliance[];
  labels: Map<string, string>;
  captainOnly: boolean;
}) {
  if (!seed) {
    const from = source.setKey ? labels.get(source.setKey) ?? source.setKey.toUpperCase() : "";
    const text = source.kind === "winner" ? `Winner of ${from}` : source.kind === "loser" ? `Loser of ${from}` : "TBD";
    return (
      <div className="pit-seed tbd">
        <span className="pit-badge">–</span>
        <span className="pit-teams">{text}</span>
        <span className="pit-wins" />
      </div>
    );
  }
  const picks = alliances.find((alliance) => alliance.seed === seed)?.picks ?? [];
  return (
    <div className={`pit-seed ${state}`}>
      <span className="pit-badge">A{seed}</span>
      <span className="pit-teams">{picks.slice(0, captainOnly ? 1 : 3).join(" · ")}</span>
      <span className="pit-wins">{wins}</span>
    </div>
  );
}

/**
 * The bracket in columns by round, upper lane above the lower one. The final takes the
 * upper lane's last column when that is empty, as it is in double elimination, so the
 * columns stay wide enough for three team numbers.
 */
function PitBracket({
  playoffs,
  alliances,
  liveSetKey,
  captainOnly = false,
}: {
  playoffs: Playoffs;
  alliances: Alliance[];
  liveSetKey?: string;
  /** The audience reads from far away, so only the captain's number fits beside each alliance. */
  captainOnly?: boolean;
}) {
  const contests = playoffs.bracket?.contests ?? [];
  const states = new Map((playoffs.resolution?.contests ?? []).map((state) => [state.setKey, state]));
  const labels = new Map(contests.map((contest) => [contest.setKey, contestName(contest)]));
  const lanes = (["upper", "lower"] as const).filter((lane) => contests.some((contest) => contest.lane === lane));
  const rounds = [...new Set(contests.filter((contest) => contest.lane !== "final").map((contest) => contest.round))].sort(
    (first, second) => first - second,
  );
  const finals = contests.filter((contest) => contest.lane === "final");
  const lastRound = rounds[rounds.length - 1];
  const finalSharesColumn =
    finals.length > 0 && lanes.length > 1 && !contests.some((contest) => contest.lane === "upper" && contest.round === lastRound);
  const columns = finalSharesColumn || finals.length === 0 ? rounds : [...rounds, -1];

  const card = (contest: Contest) => {
    const state = states.get(contest.setKey);
    const live = contest.setKey === liveSetKey;
    const done = Boolean(state?.complete);
    const side = (seed: number) =>
      done && state?.winnerSeed === seed ? "win" : done && seed && state?.loserSeed === seed ? "lose" : "";
    return (
      <div key={contest.setKey} className={`pit-contest${live ? " live" : done ? " done" : ""}`}>
        <div className="pit-contest-head">
          <span>{contestName(contest)}</span>
          <b className={live ? "live" : done ? "done" : "pending"}>
            {live ? "● LIVE" : done ? "Final" : contest.winsRequired > 1 ? `First to ${contest.winsRequired}` : ""}
          </b>
        </div>
        <PitSeedRow seed={state?.redSeed ?? 0} wins={state?.redWins ?? 0} state={side(state?.redSeed ?? 0)}
          source={contest.sourceA} alliances={alliances} labels={labels} captainOnly={captainOnly} />
        <PitSeedRow seed={state?.blueSeed ?? 0} wins={state?.blueWins ?? 0} state={side(state?.blueSeed ?? 0)}
          source={contest.sourceB} alliances={alliances} labels={labels} captainOnly={captainOnly} />
      </div>
    );
  };

  // The final sits at the top lane's end: in a column of its own (-1), or in the empty last one.
  const inColumn = (lane: "upper" | "lower", round: number, index: number): Contest[] => {
    const finalHere = lane === lanes[0] && (round === -1 || (finalSharesColumn && index === columns.length - 1));
    return finalHere ? finals : contests.filter((contest) => contest.lane === lane && contest.round === round);
  };
  const laneColumns = (lane: "upper" | "lower") =>
    columns.map((round, index) => {
      const shown = inColumn(lane, round, index);
      return (
        <div key={round} className="pit-round">
          {shown.length > 0 && (
            <span className="pit-round-label">{shown[0].lane === "final" ? "Finals" : `Round ${round}`}</span>
          )}
          <div className="pit-round-contests">{shown.map(card)}</div>
        </div>
      );
    });

  const laneTitles = { upper: lanes.length > 1 ? "Upper bracket" : "Bracket", lower: "Lower bracket" };
  return (
    <div className="pit-bracket" style={{ "--rounds": columns.length } as CSSProperties}>
      {lanes.map((lane) => (
        <section key={lane} className="pit-lane" data-in>
          <span className="pit-lane-title">{laneTitles[lane]}</span>
          <div className="pit-rounds">{laneColumns(lane)}</div>
        </section>
      ))}
    </div>
  );
}

const allianceRoles = ["Captain", "1st pick", "2nd pick", "3rd pick"];

function PitAlliances({ alliances, out }: { alliances: Alliance[]; out: Set<number> }) {
  return (
    <div className="pit-alliances">
      {alliances.map((alliance) => {
        const eliminated = out.has(alliance.seed);
        return (
          <section key={alliance.seed} className={eliminated ? "pit-alliance out" : "pit-alliance alive"} data-in>
            <h2>
              Alliance {alliance.seed}
              <span>{eliminated ? "Out" : "In"}</span>
            </h2>
            <ul>
              {alliance.picks.map((team, index) => (
                <li key={team}>
                  <span>{team}</span>
                  <small>{allianceRoles[index] ?? "Pick"}</small>
                </li>
              ))}
              {(alliance.backups ?? []).map((team) => (
                <li key={team}>
                  <span>{team}</span>
                  <small>Backup</small>
                </li>
              ))}
            </ul>
          </section>
        );
      })}
    </div>
  );
}

/**
 * The audience bracket scene: the same bracket and alliance pages as the pit screen,
 * rotating, with captain numbers only so every word stays readable from the stands.
 */
export function usePlayoffsView() {
  const playoffs = usePublic("/api/v1/playoffs", noPlayoffs);
  const { alliances } = usePublic("/api/v1/alliances", noAlliances);
  const liveSetKey = useLiveSetKey();
  const showBracket = useTicker(rotateSeconds) % 2 === 0;
  const contests = playoffs.bracket?.contests ?? [];
  const states = new Map((playoffs.resolution?.contests ?? []).map((state) => [state.setKey, state]));
  const champion = playoffs.resolution?.championSeed;
  const live = contests.find((contest) => contest.setKey === liveSetKey);
  const info = champion ? `Champion: Alliance ${champion}` : live ? `On field: ${contestName(live)}` : undefined;
  const body = showBracket ? (
    <PitBracket playoffs={playoffs} alliances={alliances} liveSetKey={liveSetKey} captainOnly />
  ) : (
    <PitAlliances alliances={alliances} out={eliminatedSeeds(contests, states)} />
  );
  return { title: showBracket ? "Bracket" : "Alliance", info, body };
}

/** Rotates between the bracket and the alliances, each in the pit frame. */
export function BracketScreen() {
  const playoffs = usePublic("/api/v1/playoffs", noPlayoffs);
  const { alliances } = usePublic("/api/v1/alliances", noAlliances);
  const liveSetKey = useLiveSetKey();
  const showBracket = useTicker(rotateSeconds) % 2 === 0;
  const contests = playoffs.bracket?.contests ?? [];
  const states = new Map((playoffs.resolution?.contests ?? []).map((state) => [state.setKey, state]));
  const out = eliminatedSeeds(contests, states);
  const champion = playoffs.resolution?.championSeed;
  const live = contests.find((contest) => contest.setKey === liveSetKey);
  const liveState = live && states.get(live.setKey);
  const next = contests.find((contest) => {
    const state = states.get(contest.setKey);
    return contest !== live && !state?.complete && state?.redSeed && state.blueSeed;
  });
  const nextState = next && states.get(next.setKey);
  const doubleElimination = contests.some((contest) => contest.lane === "lower");
  const finals = contests.find((contest) => contest.lane === "final");
  const chip: PitChip | undefined = champion
    ? { tone: "good", text: `Champion: Alliance ${champion}` }
    : live
      ? { tone: "good", text: `On field: ${contestName(live)}` }
      : undefined;
  const lines: ReactNode[] = [
    live && liveState && (
      <>
        On field: <b>{contestName(live)}</b> · Alliance {liveState.redSeed} vs Alliance {liveState.blueSeed}
      </>
    ),
    next && nextState && (
      <>
        Next: <b>{contestName(next)}</b> · Alliance {nextState.redSeed} vs Alliance {nextState.blueSeed}
      </>
    ),
    doubleElimination && "Lose twice and you are out · upper bracket losers drop to the lower bracket",
    finals && finals.winsRequired > 1 && `The first alliance to win ${finals.winsRequired} finals matches is champion`,
    !showBracket && "Yellow: still in the playoffs · faded: eliminated",
  ].filter(Boolean);
  return (
    <PitFrame
      title={showBracket ? "Bracket" : "Alliance"}
      phase="Playoffs"
      chip={chip}
      lines={lines}
      rotation={{ index: showBracket ? 0 : 1, total: 2, label: showBracket ? "Bracket" : "Alliance" }}
    >
      {showBracket ? (
        <PitBracket playoffs={playoffs} alliances={alliances} liveSetKey={liveSetKey} />
      ) : (
        <PitAlliances alliances={alliances} out={out} />
      )}
    </PitFrame>
  );
}
