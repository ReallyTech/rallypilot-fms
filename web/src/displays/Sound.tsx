import { useEffect, useRef, useState } from "react";
import { useField, type FieldSnapshot } from "../field";
import { usePublic } from "./data";

interface SeasonPhases {
  info: { id: string };
  phases: { name: string; kind: string }[];
}

const noSeasons = { seasons: [] as SeasonPhases[] };

/** Rarely changes, so one read per load is close enough. */
const seasonsRefreshMs = 600000;

const sounds = {
  auto: "Start Auto_normalized.wav",
  teleop: "Start Teleop_normalized.wav",
  endgame: "Start of End Game_normalized.wav",
  matchEnd: "Match End_normalized.wav",
  // The system has no pause feature, so this sound is free for aborts. Nothing plays at
  // the pause between auto and teleop.
  abort: "Match Pause_normalized.wav",
};

const silentClip = "data:audio/wav;base64,UklGRiYAAABXQVZFZm10IBAAAAABAAEAQB8AAEAfAAABAAgAZGF0YQIAAACAgA==";

const revealToneHz = 660;
const revealToneVolume = 0.12;
const revealToneSeconds = 0.18;

/** Plays match sounds on the audience display. Files come from each event's static folder. */
export function Sound({ enabled }: { enabled: boolean }) {
  const { snapshot, match, presentation } = useField();
  const { seasons } = usePublic("/api/v1/seasons", noSeasons, seasonsRefreshMs);
  const [unlocked, setUnlocked] = useState(false);
  const player = useRef<HTMLAudioElement | null>(null);
  const toneContext = useRef<AudioContext | null>(null);
  // Starts at the current state, so opening the page mid-match plays nothing.
  const previousSnapshot = useRef<FieldSnapshot | null>(snapshot);
  const previousMode = useRef(presentation?.audience);
  const teleopPlayed = useRef(false);

  useEffect(() => {
    const before = previousSnapshot.current;
    previousSnapshot.current = snapshot;
    if (!before || !snapshot || !enabled || !unlocked) {
      return;
    }
    const phaseKind = seasons
      .find((season) => season.info.id === match?.score.seasonId)
      ?.phases.find((phase) => phase.name === snapshot.phase)?.kind;

    let file = "";
    if (before.state !== "running" && snapshot.state === "running") {
      teleopPlayed.current = false;
      if (snapshot.phase === "auto") {
        file = sounds.auto;
      }
    }
    if (snapshot.state === "running" && before.phase !== snapshot.phase) {
      if (phaseKind === "teleop" && !teleopPlayed.current) {
        teleopPlayed.current = true;
        file = sounds.teleop;
      }
      if (snapshot.phase === "endgame") {
        file = sounds.endgame;
      }
    }
    if (before.state === "running" && snapshot.state === "post_match") {
      file = snapshot.aborted ? sounds.abort : sounds.matchEnd;
    }
    if (file && player.current) {
      player.current.src = `/static/audio/${encodeURIComponent(file)}`;
      // A missing file must never break the screen.
      player.current.play().catch(() => undefined);
    }
  }, [snapshot, match?.score.seasonId, seasons, enabled, unlocked]);

  useEffect(() => {
    const before = previousMode.current;
    previousMode.current = presentation?.audience;
    const context = toneContext.current;
    if (before && before !== "results" && presentation?.audience === "results" && enabled && context) {
      const oscillator = context.createOscillator();
      const volume = context.createGain();
      oscillator.frequency.value = revealToneHz;
      volume.gain.value = revealToneVolume;
      oscillator.connect(volume);
      volume.connect(context.destination);
      oscillator.start();
      oscillator.stop(context.currentTime + revealToneSeconds);
    }
  }, [presentation?.audience, enabled]);

  if (!enabled || unlocked) {
    return null;
  }
  // Browsers play nothing until someone has clicked on the page.
  return (
    <button
      className="sound-unlock"
      onClick={() => {
        player.current = new Audio(silentClip);
        player.current.play().catch(() => undefined);
        toneContext.current = new AudioContext();
        toneContext.current.resume().catch(() => undefined);
        setUnlocked(true);
      }}
    >
      Enable sound
    </button>
  );
}
