import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import type { AllianceName } from "../field";
import { usePlayoffsView } from "./BracketScreen";
import { formatClock, useSecondsUntil } from "./data";
import { RankingsTable } from "./ListScreens";
import { hubActive } from "./MatchBar";
import { Logo, MarqueeName } from "./parts";
import { TeamAvatar } from "./TeamAvatar";
import { replayResults, runTransition, type SceneHost, type SceneName } from "./transitions";
import {
  useAllianceSelection,
  useAudienceMode,
  useMatchLoad,
  useMatchTime,
  useRealtimeScore,
  useScorePosted,
  useServerNow,
  type AudienceModeTopic,
} from "./topics";

/** The plain logo, for screens that only ever show it. */
export function LogoScreen() {
  return (
    <div className="screen-center">
      <Logo />
    </div>
  );
}

type Sides = readonly AllianceName[];
const sideClass = (index: number) => (index === 0 ? "left" : "right");

function Head({ title, info, withLogo = true }: { title: string; info?: string; withLogo?: boolean }) {
  return (
    <div className="head" data-in>
      {withLogo && (
        <div className="mini-logo">
          <Logo />
        </div>
      )}
      <h1>{title}</h1>
      {info && <div className="info">{info}</div>}
    </div>
  );
}

function LogoScene({ backdrop }: { backdrop: boolean }) {
  return (
    <>
      {backdrop && <div className="logo-bg" />}
      <div className="logo-wrap">
        <div className="logo-art">
          <Logo />
        </div>
      </div>
    </>
  );
}

function PreviewScene({ sides, half }: { sides: Sides; half: boolean }) {
  const loaded = useMatchLoad();
  const match = loaded?.match;
  const isPlayoff = match?.type === "playoff";
  const title = (match?.key || "Next match").toUpperCase();
  return (
    <div className={half ? "frame half" : "frame full"}>
      <Head title={title} info={match ? "NEXT MATCH" : undefined} withLogo={!half} />
      <div className="lineup">
        {sides.map((side, index) => {
          const seed = side === "red" ? match?.redSeed : match?.blueSeed;
          const from = sideClass(index);
          const stations = (loaded?.stations ?? []).filter(
            (station) => station.team && station.station.startsWith(side === "red" ? "R" : "B"),
          );
          return (
            <div className={`lineup-side ${side}`} key={side}>
              <h2 data-in={from}>
                {side.toUpperCase()} ALLIANCE{isPlayoff && seed ? ` ${seed}` : ""}
              </h2>
              <div className="cards">
                {stations.map((station) => (
                  <div className="team-tile" data-in={from} key={station.station}>
                    <TeamAvatar team={station.team?.number ?? 0} />
                    <div>
                      <div className="num">{station.team?.number}</div>
                      {half ? (
                        <MarqueeName className="name" text={station.team?.name ?? ""} />
                      ) : (
                        <div className="name">{station.team?.name}</div>
                      )}
                      {!isPlayoff && station.rank > 0 && <div className="rank">RANK {station.rank}</div>}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}

type BarCard = "" | "yellow" | "red";

/** A card given in this match wins over a yellow carried in from an earlier one. */
function barCard(liveCard: string | undefined, carriesYellow: boolean): BarCard {
  if (liveCard === "red" || liveCard === "dq") {
    return "red";
  }
  return liveCard === "yellow" || carriesYellow ? "yellow" : "";
}

function HubRing({ active }: { active: boolean }) {
  return (
    <svg className={active ? "hub-ring on" : "hub-ring"} viewBox="0 0 64 64" aria-label={active ? "Hub active" : "Hub inactive"}>
      <circle cx="32" cy="32" r="26" />
      <text x="32" y="33">
        HUB
      </text>
    </svg>
  );
}

/**
 * The score bar, laid out as at official events: each alliance's teams at the outer
 * edge with any card they hold, the game's counters, then the score next to the clock.
 */
function MatchScene({ sides }: { sides: Sides }) {
  const clock = useMatchTime();
  const score = useRealtimeScore();
  const loaded = useMatchLoad();
  const match = loaded?.match;
  const isPlayoff = match?.type === "playoff";
  const series = loaded?.series;
  const liveCards = score && match && score.matchKey === match.key ? score.cards : {};
  const gameState = score?.state as Record<AllianceName, { wonAuto?: boolean }> | null | undefined;

  const side = (alliance: AllianceName, index: number) => {
    const from = index === 0 ? "out-left" : "out-right";
    const seed = alliance === "red" ? match?.redSeed : match?.blueSeed;
    const stations = (loaded?.stations ?? []).filter(
      (station) => station.team && station.station.startsWith(alliance === "red" ? "R" : "B"),
    );
    const details = score?.[alliance].details;
    return (
      <div className={`side ${alliance} ${sideClass(index)}`} key={alliance}>
        {isPlayoff && seed ? (
          <div className="side-alliance" data-in={from} aria-label={`Alliance ${seed}`}>
            <b>{seed}</b>
          </div>
        ) : null}
        <div className="side-teams" data-in={from}>
          {stations.map((station) => {
            const number = station.team?.number ?? 0;
            const card = barCard(liveCards?.[String(number)], station.yellowCard ?? false);
            return (
              <div className="side-team" data-card={card || undefined} key={station.station}>
                <TeamAvatar team={number} />
                <span>{number}</span>
              </div>
            );
          })}
        </div>
        {score?.seasonId === "frc2026" && (
          <div className="side-fields" data-in={from}>
            <div className="fuel-count">
              <b>{String(details?.numFuel ?? 0)}</b>
              <small>/ {String(details?.fuelGoal ?? 0)}</small>
            </div>
            <HubRing active={hubActive(clock?.phase, gameState?.[alliance]?.wonAuto)} />
          </div>
        )}
        <div className="bar-score" data-in="pop">
          {score?.[alliance].score ?? 0}
        </div>
      </div>
    );
  };

  const matchName = (match?.key ?? "").toUpperCase();
  const seriesText =
    isPlayoff && series && (series.winsRequired ?? 1) > 1
      ? ` · ${sides[0] === "red" ? series.redWins : series.blueWins}-${sides[0] === "red" ? series.blueWins : series.redWins}`
      : "";
  return (
    <div className="bar">
      {side(sides[0], 0)}
      <div className="bar-clock">
        <div className="mini-logo">
          <Logo />
        </div>
        <b>{formatClock(clock?.secondsRemaining ?? 0)}</b>
        <small>
          {matchName}
          {seriesText}
        </small>
      </div>
      {side(sides[1], 1)}
    </div>
  );
}

/**
 * A score that the transition counts up from zero. It listens for events on itself so
 * the count runs in step with the rest of the reveal.
 */
function CountUp({ value }: { value: number }) {
  const [shown, setShown] = useState(value);
  const element = useRef<HTMLDivElement>(null);
  const latest = useRef(value);
  latest.current = value;

  useEffect(() => setShown(value), [value]);

  useEffect(() => {
    const node = element.current;
    if (!node) return undefined;
    let frame = 0;
    const prepare = () => {
      cancelAnimationFrame(frame);
      setShown(0);
    };
    const count = (event: Event) => {
      const duration = (event as CustomEvent<number>).detail;
      const started = performance.now();
      const step = (now: number) => {
        const progress = Math.min(1, (now - started) / duration);
        setShown(Math.round(latest.current * (1 - Math.pow(1 - progress, 3))));
        if (progress < 1) frame = requestAnimationFrame(step);
      };
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(step);
    };
    node.addEventListener("scores:prepare", prepare);
    node.addEventListener("scores:count", count);
    return () => {
      cancelAnimationFrame(frame);
      node.removeEventListener("scores:prepare", prepare);
      node.removeEventListener("scores:count", count);
    };
  }, []);

  return (
    <div className="big-score" data-count-up ref={element}>
      {shown}
    </div>
  );
}

function ResultsScene({ sides }: { sides: Sides }) {
  const posted = useScorePosted();
  const match = posted?.match;
  const isQualification = match?.type === "qualification";
  const cards = Object.entries(posted?.cards ?? {});
  const notes = [
    posted?.tiebreakReason ? `Tiebreaker: ${posted.tiebreakReason.replaceAll("_", " ")}` : "",
    isQualification && posted?.rankChanges?.length
      ? `Rank changes: ${posted.rankChanges.map((change) => `${change.team} ${change.before} → ${change.after}`).join(" · ")}`
      : "",
    cards.length > 0 ? `Cards: ${cards.map(([team, card]) => `${team} ${card}`).join(" · ")}` : "",
  ].filter(Boolean);

  return (
    <div className="frame full">
      <Head title={`RESULTS · ${(match?.key ?? "").toUpperCase()}`} />
      <div className="result-cols">
        {sides.map((side, index) => {
          const totals = posted?.totals?.[side];
          return (
            <div className={`result ${side}`} data-in={sideClass(index)} key={side}>
              <div className="title">
                {side.toUpperCase()}
                {match?.winner === side && <span className="winner">WINNER</span>}
              </div>
              <CountUp value={totals?.score ?? 0} />
              <div className="breakdown">
                <span>Match points</span>
                <span>{totals?.matchPoints ?? 0}</span>
                <span>Foul points</span>
                <span>{totals?.foulPoints ?? 0}</span>
                {isQualification && (
                  <>
                    <span>Ranking points</span>
                    <span>{totals?.rankingPoints ?? 0}</span>
                  </>
                )}
              </div>
            </div>
          );
        })}
      </div>
      {notes.map((note) => (
        <p className="result-note" data-in key={note}>
          {note}
        </p>
      ))}
    </div>
  );
}

function RankingsScene() {
  return (
    <div className="frame full">
      <Head title="RANKINGS" />
      <RankingsTable />
    </div>
  );
}

function BracketScene() {
  const { title, info, body } = usePlayoffsView();
  return (
    <div className="frame full">
      <Head title={title.toUpperCase()} info={info} />
      {body}
    </div>
  );
}

const noSelection = {
  alliances: [] as { seed: number; picks: number[] }[],
  currentSeed: 0,
  available: [] as { team: number; rank: number; declined: boolean }[],
  timerEndsAtMs: 0,
};

function AllianceSelectionScene() {
  const selection = useAllianceSelection() ?? noSelection;
  const remaining = useSecondsUntil(selection.timerEndsAtMs || undefined, useServerNow());
  return (
    <div className="frame full">
      <Head title="ALLIANCE SELECTION" />
      <div className="selection-grid">
        {selection.alliances.map((alliance) => (
          <section key={alliance.seed} className={alliance.seed === selection.currentSeed ? "on-clock" : undefined} data-in>
            <h2>Alliance {alliance.seed}</h2>
            <p>{alliance.picks.join(" · ")}</p>
          </section>
        ))}
      </div>
      {selection.currentSeed > 0 && (
        <p className="selection-status" data-in>
          Alliance {selection.currentSeed} picking{selection.timerEndsAtMs > 0 && ` · ${formatClock(remaining)}`}
        </p>
      )}
      <p className="selection-available" data-in>
        Available:{" "}
        {selection.available
          .filter((candidate) => !candidate.declined)
          .map((candidate) => candidate.team)
          .join(" · ")}
      </p>
    </div>
  );
}

function BreakScene() {
  const presentation = useAudienceMode();
  const remaining = useSecondsUntil(presentation?.break?.endsAtMs, useServerNow());
  const nextKey = presentation?.break?.nextMatchKey;
  return (
    <div className="box">
      <h1 data-in>{(presentation?.break?.label || "Break").toUpperCase()}</h1>
      <strong data-in>{formatClock(remaining)}</strong>
      {nextKey && <p data-in>Next: {nextKey.toUpperCase()}</p>}
    </div>
  );
}

function MessageScene() {
  const presentation = useAudienceMode();
  return (
    <div className="box">
      <h1 data-in>{presentation?.message.title}</h1>
      {presentation?.message.subtitle && <p data-in>{presentation.message.subtitle}</p>}
    </div>
  );
}

function sceneContent(name: SceneName, sides: Sides): ReactNode {
  switch (name) {
    case "logo":
      return <LogoScene backdrop={false} />;
    case "logo_backdrop":
      return <LogoScene backdrop />;
    case "preview":
      return <PreviewScene sides={sides} half={false} />;
    case "preview_half":
      return <PreviewScene sides={sides} half />;
    case "match":
      return <MatchScene sides={sides} />;
    case "results":
      return <ResultsScene sides={sides} />;
    case "rankings":
      return <RankingsScene />;
    case "bracket":
      return <BracketScene />;
    case "alliance_selection":
      return <AllianceSelectionScene />;
    case "break":
      return <BreakScene />;
    case "message":
      return <MessageScene />;
    default:
      return null;
  }
}

const sceneNames: SceneName[] = [
  "blank",
  "logo",
  "logo_backdrop",
  "preview",
  "preview_half",
  "match",
  "results",
  "bracket",
  "rankings",
  "alliance_selection",
  "break",
  "message",
];

interface Wanted {
  name: SceneName;
  /** Tells two results apart, so a newer one is revealed again. */
  key: string;
}

function wantedScene(presentation: AudienceModeTopic | undefined): Wanted {
  const mode = presentation?.audience as SceneName | undefined;
  const name = mode && sceneNames.includes(mode) ? mode : "blank";
  return { name, key: name === "results" ? (presentation?.resultMatchKey ?? "") : "" };
}

/**
 * The audience display. One operator choice changes what every audience screen shows,
 * and each change plays a transition. Changes that arrive mid-transition wait, and only
 * the latest is played.
 */
export function AudienceScreen({ sides }: { sides: Sides }) {
  const wanted = wantedScene(useAudienceMode());
  const [mounted, setMounted] = useState<{ names: SceneName[]; version: number }>({ names: [], version: 0 });
  const root = useRef<HTMLDivElement>(null);
  const morph = useRef<HTMLDivElement>(null);
  const commitWaiters = useRef<(() => void)[]>([]);
  const wantedRef = useRef(wanted);
  wantedRef.current = wanted;
  const engine = useRef({ shown: { name: "blank", key: "" } as Wanted, running: false, alive: true });

  useLayoutEffect(() => {
    const waiters = commitWaiters.current;
    commitWaiters.current = [];
    waiters.forEach((resolve) => resolve());
  }, [mounted]);

  useEffect(() => {
    const state = engine.current;
    state.alive = true;
    return () => {
      state.alive = false;
      const waiters = commitWaiters.current;
      commitWaiters.current = [];
      waiters.forEach((resolve) => resolve());
    };
  }, []);

  const host = useMemo<SceneHost>(
    () => ({
      scene: (name) => root.current?.querySelector<HTMLElement>(`[data-scene="${name}"]`) ?? null,
      mount: (names) =>
        new Promise<void>((resolve) => {
          if (!engine.current.alive) {
            resolve();
            return;
          }
          commitWaiters.current.push(resolve);
          setMounted((current) => ({ names, version: current.version + 1 }));
        }),
      morph: () => morph.current,
      stage: () => root.current?.closest<HTMLElement>(".stage") ?? null,
    }),
    [],
  );

  useEffect(() => {
    const state = engine.current;
    if (state.running) return;
    state.running = true;
    void (async () => {
      try {
        while (state.alive) {
          const target = wantedRef.current;
          const shown = state.shown;
          if (target.name === shown.name && target.key === shown.key) break;
          try {
            if (target.name === shown.name) {
              await replayResults(host);
            } else {
              await runTransition(host, shown.name, target.name);
            }
          } catch {
            // A transition that cannot play must not leave the screen stuck between two screens.
            await host.mount(target.name === "blank" ? [] : [target.name]);
            const scene = host.scene(target.name);
            if (scene) scene.hidden = false;
          }
          state.shown = target;
        }
      } finally {
        state.running = false;
      }
    })();
  }, [wanted.name, wanted.key, host]);

  return (
    <div className="audience" ref={root}>
      {mounted.names.map((name) => (
        <div className="scene" data-scene={name} key={name}>
          {sceneContent(name, sides)}
        </div>
      ))}
      <div className="morph" ref={morph} hidden />
    </div>
  );
}
