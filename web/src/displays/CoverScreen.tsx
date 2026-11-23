import { useEventName } from "./data";
import { useMatchLoad } from "./topics";

/**
 * The first seconds of each match recording: the event's logo, its name and the
 * match on the field. OBS shows this page while it records the cover.
 */
export function CoverScreen() {
  const eventName = useEventName();
  const match = useMatchLoad()?.match;
  return (
    <div className="cover">
      <img
        className="cover-logo"
        src="/api/v1/event/logo/wide"
        alt=""
        onError={(event) => {
          // Without a logo the name and match stay centered.
          event.currentTarget.style.display = "none";
        }}
      />
      <p className="cover-event">{eventName}</p>
      {match && <h1 className="cover-match">{match.label}</h1>}
    </div>
  );
}
