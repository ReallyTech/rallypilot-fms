import type { ReactNode } from "react";
import { useEventName, useNexus, useTicker } from "./data";
import { Logo } from "./parts";

/** How long each line of the footer stays before the next one rolls up. */
const tickerSeconds = 5;
/** The header clock only shows minutes, so it need not tick every second. */
const clockRefreshSeconds = 10;

export interface PitChip {
  tone: "good" | "warn";
  text: string;
}

/** Which of a screen's rotating pages is showing, drawn as dots in the footer. */
export interface PitRotation {
  index: number;
  total: number;
  label: string;
}

function PitClock() {
  useTicker(clockRefreshSeconds);
  const time = new Date().toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false });
  return <span className="pit-clock">{time}</span>;
}

/** One line of information at a time, each rolling up out of the way of the next. */
function PitTicker({ lines }: { lines: ReactNode[] }) {
  const ticks = useTicker(tickerSeconds);
  if (lines.length === 0) {
    return <div className="pit-ticker" />;
  }
  const current = ticks % lines.length;
  const previous = (current - 1 + lines.length) % lines.length;
  return (
    <>
      <div className="pit-ticker">
        {lines.map((line, index) => (
          <span
            key={index}
            className={index === current ? "on" : lines.length > 1 && index === previous ? "off" : undefined}
          >
            {line}
          </span>
        ))}
      </div>
      {lines.length > 1 && (
        <span className="pit-ticker-count">
          {current + 1} / {lines.length}
        </span>
      )}
    </>
  );
}

/**
 * The frame every pit screen shares: a title bar with the event, the screen's name,
 * a status chip, the time and the logo, then the screen itself, then a footer that
 * rotates through lines of information. The body is transparent, so a display's
 * background parameter still shows behind the content.
 */
export function PitFrame({
  title,
  phase,
  chip,
  lines,
  rotation,
  children,
}: {
  title: string;
  phase?: string;
  chip?: PitChip;
  lines: ReactNode[];
  rotation?: PitRotation;
  children: ReactNode;
}) {
  const eventName = useEventName();
  const nexus = useNexus();
  const kicker = [eventName, phase].filter(Boolean).join(" · ");
  // Nexus asks for credit wherever its data shows.
  const nexusLines: ReactNode[] = nexus.enabled
    ? [
        nexus.nowQueuing && (
          <>
            <b>Now queuing:</b> {nexus.nowQueuing} <small className="pit-source">frc.nexus</small>
          </>
        ),
        ...nexus.announcements.map((announcement) => (
          <>
            <b>Announcement:</b> {announcement.text} <small className="pit-source">frc.nexus</small>
          </>
        )),
      ].filter(Boolean)
    : [];
  return (
    <div className="pit">
      <header className="pit-top">
        <div className="pit-title">
          {kicker && <span className="pit-kicker">{kicker}</span>}
          <h1>{title}</h1>
        </div>
        {chip && <span className={`pit-chip ${chip.tone}`}>{chip.text}</span>}
        <PitClock />
        <div className="pit-logo">
          <Logo />
        </div>
      </header>
      <div className="pit-body">{children}</div>
      <footer className="pit-bottom">
        <PitTicker lines={[...lines, ...nexusLines]} />
        {rotation && (
          <>
            <div className="pit-dots" aria-hidden>
              {Array.from({ length: rotation.total }, (_, index) => (
                <i key={index} className={index === rotation.index ? "on" : undefined} />
              ))}
            </div>
            <span>{rotation.label}</span>
          </>
        )}
      </footer>
    </div>
  );
}
