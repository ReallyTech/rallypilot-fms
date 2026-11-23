import { FieldStreamProvider, useField } from "../field";
import { AudienceScreen, LogoScreen } from "./AudienceScreens";
import { BracketScreen } from "./BracketScreen";
import { CoverScreen } from "./CoverScreen";
import { usePublic, useRedOnLeft, useTeams, useTicker } from "./data";
import { AnnouncerScreen, QueueingScreen, RankingsScreen } from "./ListScreens";
import { MatchBar } from "./MatchBar";
import { Logo, TeamCard } from "./parts";
import { Sound } from "./Sound";
import { StationScreen } from "./StationScreen";
import { Stage, backgroundFrom } from "./Stage";
import type { DisplayProps } from "./registry";
import { stationTeams, useAudienceMode, useLowerThird, useMatchLoad } from "./topics";

/** Screens composited over video default to solid green; the rest default to dark. */
const keyedTypes = ["audience", "wall", "lower_third"];
const defaultDarkBackground = "#101827";
const defaultSponsorSeconds = 10;
/** These show station links or schedule lateness, which only the field stream carries. */
const fieldStreamTypes = ["field_monitor", "station", "queueing"];

function FieldStatus({ station }: { station?: string }) {
  const { snapshot } = useField();
  // A station screen has the loaded match's team records; the field monitor reads the list.
  const loadedTeams = stationTeams(useMatchLoad());
  const listedTeams = useTeams();
  const teams = loadedTeams.length > 0 ? loadedTeams : listedTeams;
  const shown = snapshot?.stations.filter(
    (candidate) => candidate.team > 0 && (!station || candidate.station === station),
  );
  return (
    <div className="screen-panel">
      <Logo square />
      <h1>{station ?? "Field connections"} · {snapshot?.secondsRemaining ?? 0}</h1>
      <div className="alliance-grid">
        {shown?.map((candidate) => (
          <section className={candidate.station.startsWith("R") ? "red" : "blue"} key={candidate.station}>
            <h2>{candidate.station}</h2>
            <TeamCard number={candidate.team} teams={teams} />
            <p>{candidate.eStop ? "E-STOP" : candidate.aStop ? "A-STOP" : candidate.enabled ? "ENABLED" : "DISABLED"}</p>
            {!snapshot?.noDriverStations && (
              <p>
                DS {candidate.link.ds ? "OK" : "offline"} · Radio {candidate.link.radio ? "OK" : "offline"} · Robot{" "}
                {candidate.link.robot ? "OK" : "offline"}
              </p>
            )}
          </section>
        ))}
      </div>
    </div>
  );
}

function LowerThird() {
  const lowerThird = useLowerThird();
  if (!lowerThird?.visible) {
    return null;
  }
  return (
    <div className="lower-third">
      <Logo square />
      <div>
        <h1>{lowerThird.title}</h1>
        <p>{lowerThird.subtitle}</p>
      </div>
    </div>
  );
}

const noSponsors = { sponsors: [] as string[] };

function Sponsors({ seconds }: { seconds: number }) {
  const { sponsors } = usePublic("/api/v1/static/sponsors", noSponsors);
  const ticks = useTicker(seconds);
  if (sponsors.length === 0) {
    return null;
  }
  return (
    <img className="sponsor-image" alt="" src={`/static/sponsors/${encodeURIComponent(sponsors[ticks % sponsors.length])}`} />
  );
}

/** Beside the field: the bar while a match runs, otherwise only the logo. */
function WallScreen({ sides }: { sides: readonly ("red" | "blue")[] }) {
  const presentation = useAudienceMode();
  return presentation?.audience === "match" ? <MatchBar sides={sides} large /> : <LogoScreen />;
}

function ScreenBody({ type, params }: { type: string; params: URLSearchParams }) {
  // A display follows the field's orientation; "reversed" flips one display placed the other way.
  const redOnLeft = useRedOnLeft() !== (params.get("reversed") === "1");
  const sides = redOnLeft ? (["red", "blue"] as const) : (["blue", "red"] as const);
  switch (type) {
    case "audience":
      return (
        <>
          <Sound enabled={params.get("sound") === "1"} />
          <AudienceScreen sides={sides} />
          {/* Like Cheesy Arena, a caption shows over whatever the audience screen shows. */}
          <LowerThird />
        </>
      );
    case "wall":
      return <WallScreen sides={sides} />;
    case "announcer":
      return <AnnouncerScreen />;
    case "queueing":
      return <QueueingScreen />;
    case "rankings":
      return <RankingsScreen />;
    case "bracket":
      return <BracketScreen />;
    case "field_monitor":
      return <FieldStatus />;
    case "station":
      return <StationScreen station={params.get("station") ?? "R1"} />;
    case "lower_third":
      return <LowerThird />;
    case "cover":
      return <CoverScreen />;
    case "sponsors":
      return <Sponsors seconds={Number(params.get("seconds")) || defaultSponsorSeconds} />;
    default:
      return null;
  }
}

/** One display, chosen by its type parameter. */
export function Screens({ params }: DisplayProps) {
  const type = params.get("type") ?? "audience";
  const fallback = keyedTypes.includes(type) ? undefined : defaultDarkBackground;
  return (
    <Stage background={backgroundFrom(params, fallback)}>
      {fieldStreamTypes.includes(type) ? (
        <FieldStreamProvider>
          <ScreenBody type={type} params={params} />
        </FieldStreamProvider>
      ) : (
        <ScreenBody type={type} params={params} />
      )}
    </Stage>
  );
}
