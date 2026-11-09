import { useEffect, useState } from "react";
import { useField } from "../field";
import { Stage } from "./Stage";
import { Sound } from "./Sound";
import { TeamAvatar } from "./TeamAvatar";
import type { DisplayProps } from "./registry";
interface Team {
  number: number;
  name: string;
  schoolName: string;
  rookieYear: number;
}
interface ScheduledMatch {
  type: string;
  key: string;
  label: string;
  teams: number[];
  scheduledTime: number;
  winner: string;
}
interface Ranking {
  team: number;
  rank: number;
}
function usePublic<Value>(path: string, initial: Value): Value {
  const [value, setValue] = useState(initial);
  useEffect(() => {
    let active = true;
    const refresh = () =>
      fetch(path)
        .then((response) => (response.ok ? response.json() : null))
        .then((data) => {
          if (active && data) setValue(data);
        })
        .catch(() => {});
    refresh();
    const timer = setInterval(refresh, 5000);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [path]);
  return value;
}
function Logo({ square = false }: { square?: boolean }) {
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
export function Screens({ params }: DisplayProps) {
  const { snapshot, match, presentation } = useField();
  const type = params.get("type") || "audience";
  const mode = type === "audience" ? (presentation?.audience ?? "blank") : type;
  const [tick, setTick] = useState(0);
  useEffect(() => {
    const timer = setInterval(() => setTick((value) => value + 1), 1000);
    return () => clearInterval(timer);
  }, []);
  const teams = usePublic<{ teams: Team[] }>("/api/v1/teams", { teams: [] }).teams;
  const schedule = usePublic<{ matches: ScheduledMatch[] }>("/api/v1/matches", { matches: [] }).matches;
  const rankings = usePublic<{ rankings: Ranking[] }>("/api/v1/rankings", { rankings: [] }).rankings;
  const alliances = usePublic<{ alliances: { seed: number; picks: number[] }[] }>("/api/v1/alliances", {
    alliances: [],
  }).alliances;
  const awards = usePublic<{ awards: { key: string; name: string; team: number; person: string }[] }>(
    "/api/v1/awards",
    { awards: [] },
  ).awards;
  const selection = usePublic<{
    alliances: { seed: number; picks: number[] }[];
    currentSeed: number;
    available: { team: number; rank: number; declined: boolean }[];
    timerEndsAtMs?: number;
  }>("/api/v1/alliance-selection", { alliances: [], currentSeed: 0, available: [] });
  const sponsors = usePublic<{ sponsors: string[] }>("/api/v1/static/sponsors", { sponsors: [] }).sponsors;
  const resultKey = presentation?.resultMatchKey || "none";
  const official = usePublic<{ score?: { cards: Record<string, string> } }>(
    `/api/v1/matches/${encodeURIComponent(resultKey)}/result`,
    {},
  );
  const resultData = usePublic<{
    rankChanges?: { team: number; before: number; after: number }[];
    totals?: {
      red: { score: number; foulPoints: number; rankingPoints: number };
      blue: { score: number; foulPoints: number; rankingPoints: number };
    };
  }>(`/api/v1/displays/results/${encodeURIComponent(resultKey)}`, {});
  const playoffs = usePublic<{
    resolution?: {
      contests: {
        setKey: string;
        redSeed: number;
        blueSeed: number;
        redWins: number;
        blueWins: number;
        winnerSeed: number;
      }[];
    };
  }>("/api/v1/playoffs", {});
  const currentTeams = match?.match?.teams ?? [];
  const teamCard = (number: number, dense = false) => {
    const team = teams.find((candidate) => candidate.number === number);
    return number > 0 ? (
      <div className="team-card" key={number}>
        <TeamAvatar team={number} />
        <strong>{number}</strong>
        <span>{team?.name}</span>
        <small>
          {dense ? `${team?.schoolName || ""} · Rookie ${team?.rookieYear || "—"} · ` : ""}Rank{" "}
          {rankings.find((candidate) => candidate.team === number)?.rank ?? "—"}
        </small>
      </div>
    ) : null;
  };
  const sides = params.get("reversed") === "1" ? (["blue", "red"] as const) : (["red", "blue"] as const);
  const gameState = match?.score.state as { red?: { wonAuto: boolean }; blue?: { wonAuto: boolean } } | undefined;
  const hubActive = (side: "red" | "blue") => {
    const phase = snapshot?.phase;
    const wonAuto = gameState?.[side]?.wonAuto;
    return (
      phase === "auto" ||
      phase === "transition_shift" ||
      phase === "endgame" ||
      (["shift_1", "shift_3"].includes(phase || "")
        ? !wonAuto
        : ["shift_2", "shift_4"].includes(phase || "")
          ? wonAuto
          : false)
    );
  };
  const scoreBar = (
    <div className={type === "wall" ? "score-bar wall-bar" : "score-bar"}>
      {sides.map((side, index) => (
        <div className={`score-side ${side}`} key={side}>
          <div>
            {currentTeams.slice(side === "red" ? 0 : 3, side === "red" ? 3 : 6).map((number) =>
              number > 0 ? (
                <span key={number}>
                  <TeamAvatar team={number} />
                  {number}{" "}
                </span>
              ) : null,
            )}
          </div>
          <strong>{match?.score?.[side]?.score ?? 0}</strong>
          {match?.score.seasonId === "frc2026" && (
            <p>
              FUEL {String(match.score[side].details?.numFuel ?? 0)} /{" "}
              {String(match.score[side].details?.fuelGoal ?? 0)} · HUB {hubActive(side) ? "ACTIVE" : "INACTIVE"}
            </p>
          )}
          {index === 0 && (
            <div className="match-clock">
              <Logo square />
              <b>{snapshot?.secondsRemaining ?? 0}</b>
              <small>{snapshot?.phase || snapshot?.state}</small>
            </div>
          )}
        </div>
      ))}
    </div>
  );
  const [latestKey, setLatestKey] = useState("");
  useEffect(() => {
    if (!schedule.length) return;
    let active = true;
    Promise.all(
      schedule
        .filter((candidate) => candidate.winner)
        .slice(-10)
        .map((candidate) =>
          fetch(`/api/v1/matches/${encodeURIComponent(candidate.key)}/result`)
            .then((response) => (response.ok ? response.json() : null))
            .catch(() => null),
        ),
    ).then((results) => {
      const latest = results.filter(Boolean).sort((first, second) => second.postedAt - first.postedAt)[0];
      if (active) setLatestKey(latest?.matchKey || "");
    });
    return () => {
      active = false;
    };
  }, [schedule]);
  const latestResult = usePublic<{ totals?: { red: { score: number }; blue: { score: number } } }>(
    `/api/v1/displays/results/${encodeURIComponent(latestKey || "none")}`,
    {},
  );
  const currentIndex = schedule.findIndex((candidate) => candidate.key === match?.match?.key);
  const nextMatches = schedule
    .slice(Math.max(0, currentIndex))
    .filter((candidate) => !candidate.winner || candidate.key === match?.match?.key);
  const page = Math.floor(tick / 15);
  const award = awards.find((candidate) => candidate.key === presentation?.award.key);
  const keyed = ["audience", "wall", "lower_third"].includes(type);
  const color = params.get("background");
  const background = color && /^[0-9a-fA-F]{6}$/.test(color) ? `#${color}` : keyed ? "#00ff00" : "#101827";
  return (
    <Stage background={background}>
      {type === "audience" && <Sound enabled={params.get("sound") === "1"} />}
      {mode === "logo" && (
        <div className="screen-center">
          <Logo />
        </div>
      )}
      {(mode === "match" || (mode === "wall" && presentation?.audience === "match")) && scoreBar}
      {mode === "wall" && presentation?.audience !== "match" && (
        <div className="screen-center">
          <Logo />
        </div>
      )}
      {mode === "preview" && (
        <div className="screen-panel">
          <Logo />
          <h1>{match?.match?.label || "Next match"}</h1>
          <div className="alliances">
            {sides.map((side) => (
              <section className={side} key={side}>
                <h2>
                  {side.toUpperCase()} ALLIANCE{" "}
                  {schedule.find((candidate) => candidate.key === match?.match?.key)?.type === "playoff"
                    ? alliances.find((alliance) =>
                        alliance.picks.some((number) =>
                          currentTeams.slice(side === "red" ? 0 : 3, side === "red" ? 3 : 6).includes(number),
                        ),
                      )?.seed
                    : ""}
                </h2>
                {currentTeams.slice(side === "red" ? 0 : 3, side === "red" ? 3 : 6).map((number) => teamCard(number))}
              </section>
            ))}
          </div>
        </div>
      )}
      {mode === "message" && (
        <div className="screen-center solid">
          <h1>{presentation?.message.title}</h1>
          <p>{presentation?.message.subtitle}</p>
        </div>
      )}
      {mode === "break" && (
        <div className="screen-center solid">
          <h1>{presentation?.break?.label || "Break"}</h1>
          <strong className="pair-code">
            {Math.max(
              0,
              Math.ceil(
                ((presentation?.break?.endsAtMs ?? Date.now()) -
                  ((snapshot as unknown as { serverTimeMs?: number })?.serverTimeMs ?? Date.now())) /
                  1000,
              ),
            )}
          </strong>
          <p>Next: {presentation?.break?.nextMatchKey || nextMatches[0]?.label}</p>
        </div>
      )}
      {mode === "awards" && (
        <div className="screen-center solid">
          <h1>{award?.name || "Awards"}</h1>
          {presentation?.award.revealed && <p>{award?.team ? teamCard(award.team) : award?.person}</p>}
        </div>
      )}
      {mode === "lower_third" && presentation?.lowerThird.visible && (
        <div className="lower-third">
          <Logo square />
          <div>
            <h1>{presentation.lowerThird.title}</h1>
            <p>{presentation.lowerThird.subtitle}</p>
          </div>
        </div>
      )}
      {mode === "rankings" && (
        <div className="screen-panel">
          <Logo />
          <h1>Rankings</h1>
          <table>
            <thead>
              <tr>
                <th>Rank</th>
                <th>Team</th>
                <th>Name</th>
              </tr>
            </thead>
            <tbody>
              {rankings
                .slice(
                  (page % Math.max(1, Math.ceil(rankings.length / 12))) * 12,
                  (page % Math.max(1, Math.ceil(rankings.length / 12))) * 12 + 12,
                )
                .map((ranking) => (
                  <tr key={ranking.team}>
                    <td>{ranking.rank}</td>
                    <td>{ranking.team}</td>
                    <td>{teams.find((team) => team.number === ranking.team)?.name}</td>
                  </tr>
                ))}
            </tbody>
          </table>
        </div>
      )}
      {(mode === "queueing" || mode === "announcer") && (
        <div className="screen-panel">
          <Logo />
          <h1>{mode === "announcer" ? "Announcer · Field & up next" : "Match queue"}</h1>
          {nextMatches.slice(0, mode === "queueing" ? 5 : 2).map((candidate) => (
            <section className={candidate.key === match?.match?.key ? "on-field" : "queue-row"} key={candidate.key}>
              <h2>
                {candidate.label}{" "}
                {candidate.scheduledTime ? new Date(candidate.scheduledTime).toLocaleTimeString() : ""}
              </h2>
              <div className="team-row">{candidate.teams.map((number) => teamCard(number, mode === "announcer"))}</div>
            </section>
          ))}
          {mode === "announcer" && (
            <p>
              Latest posted result: {latestKey || "None"} · Red {latestResult.totals?.red.score ?? "—"} : Blue{" "}
              {latestResult.totals?.blue.score ?? "—"}
            </p>
          )}
        </div>
      )}
      {(mode === "field_monitor" || mode === "station") && (
        <div className="screen-panel">
          <Logo square />
          <h1>
            {mode === "station" ? params.get("station") || "R1" : "Field connections"} ·{" "}
            {snapshot?.secondsRemaining ?? 0}
          </h1>
          <div className="station-grid">
            {snapshot?.stations
              .filter(
                (station) =>
                  station.team > 0 && (mode !== "station" || station.station === (params.get("station") || "R1")),
              )
              .map((station) => (
                <section className={station.station.startsWith("R") ? "red" : "blue"} key={station.station}>
                  <h2>
                    {station.station} · {station.team}
                  </h2>
                  {teamCard(station.team)}
                  <p>
                    {station.eStop ? "E-STOP" : station.aStop ? "A-STOP" : station.enabled ? "ENABLED" : "DISABLED"}
                  </p>
                  {!snapshot.noDriverStations && (
                    <p>
                      DS {station.link.ds ? "Connected" : "Offline"} · Radio{" "}
                      {station.link.radio ? "Connected" : "Offline"} · Robot{" "}
                      {station.link.robot ? "Connected" : "Offline"}
                    </p>
                  )}
                </section>
              ))}
          </div>
        </div>
      )}
      {(mode === "bracket" || mode === "alliance_selection") && (
        <div className="screen-panel">
          <Logo />
          <h1>{mode === "bracket" ? "Playoffs" : "Alliance selection"}</h1>
          {mode === "bracket" && page % 2 === 0 ? (
            <div className="bracket-grid">
              {playoffs.resolution?.contests.map((contest) => (
                <section key={contest.setKey}>
                  <h3>{contest.setKey.toUpperCase()}</h3>
                  <p>
                    Alliance {contest.redSeed || "TBD"} ({contest.redWins}) → Alliance {contest.blueSeed || "TBD"} (
                    {contest.blueWins})
                  </p>
                  <b>{contest.winnerSeed ? `Winner: Alliance ${contest.winnerSeed}` : ""}</b>
                </section>
              ))}
            </div>
          ) : (
            <div className="station-grid">
              {(mode === "bracket" ? alliances : selection.alliances).map((alliance) => (
                <section key={alliance.seed}>
                  <h2>Alliance {alliance.seed}</h2>
                  {alliance.picks.map((number) => teamCard(number))}
                </section>
              ))}
            </div>
          )}
          {mode === "alliance_selection" && (
            <p>
              Picking: Alliance {selection.currentSeed || "—"}{" "}
              {selection.timerEndsAtMs
                ? ` · ${Math.max(0, Math.ceil((selection.timerEndsAtMs - Date.now()) / 1000))} seconds`
                : ""}{" "}
              · Available:{" "}
              {selection.available
                .filter((team) => !team.declined)
                .map((team) => team.team)
                .join(" · ")}
            </p>
          )}
        </div>
      )}
      {mode === "sponsors" && sponsors.length > 0 && (
        <img
          className="sponsor-image"
          alt="Sponsor"
          src={`/static/sponsors/${encodeURIComponent(sponsors[Math.floor(tick / Number(params.get("seconds") || 10)) % sponsors.length])}`}
        />
      )}
      {mode === "results" && (
        <div className="screen-panel">
          <Logo />
          <h1>Results · {presentation?.resultMatchKey}</h1>
          <div className="alliances result-reveal">
            {sides.map((side) => (
              <section className={side} key={side}>
                <h2>
                  {side.toUpperCase()}{" "}
                  {resultData.totals &&
                  resultData.totals[side].score > resultData.totals[side === "red" ? "blue" : "red"].score
                    ? "WINNER"
                    : ""}
                </h2>
                <strong className="result-score">{resultData.totals?.[side].score ?? "—"}</strong>
                <p>
                  Foul points: {resultData.totals?.[side].foulPoints ?? "—"} · RP:{" "}
                  {resultData.totals?.[side].rankingPoints ?? "—"}
                </p>
              </section>
            ))}
          </div>
          <p>
            Rank changes:{" "}
            {resultData.rankChanges
              ?.map((change) => `${change.team}: ${change.before} → ${change.after}`)
              .join(" · ") || "—"}
          </p>
          <p>
            Cards:{" "}
            {Object.entries(official.score?.cards || {})
              .filter(([, card]) => card)
              .map(([team, card]) => `${team}: ${card}`)
              .join(" · ") || "None"}
          </p>
        </div>
      )}
    </Stage>
  );
}
