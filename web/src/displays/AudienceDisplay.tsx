import { useField } from "../field";
import { Stage, backgroundFrom } from "./Stage";
import type { DisplayProps } from "./registry";

/**
 * The first cut of the audience display: it follows every mode, and each screen's
 * full design replaces its section here. Audience screens are in English.
 */
export function AudienceDisplay({ params }: DisplayProps) {
  const { snapshot, match, presentation } = useField();
  const mode = presentation?.audience ?? "blank";

  return (
    <Stage background={backgroundFrom(params)}>
      {mode === "match" && snapshot && match && (
        <div className="audience-bar">
          <div className="audience-score red">{match.score.red.score}</div>
          <div className="audience-clock">{snapshot.secondsRemaining}</div>
          <div className="audience-score blue">{match.score.blue.score}</div>
        </div>
      )}
      {mode === "message" && presentation && (
        <div className="audience-panel">
          <h1>{presentation.message.title}</h1>
          <p>{presentation.message.subtitle}</p>
        </div>
      )}
      {mode !== "match" && mode !== "message" && mode !== "blank" && (
        <div className="audience-panel"><h1>{mode}</h1></div>
      )}
    </Stage>
  );
}
