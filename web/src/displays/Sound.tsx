import { useEffect, useRef, useState } from "react";
import { useField } from "../field";
interface Season {
  info: { id: string };
  phases: { name: string; kind: string }[];
}
export function Sound({ enabled }: { enabled: boolean }) {
  const { snapshot, match, presentation } = useField();
  const audio = useRef<HTMLAudioElement | null>(null);
  const context = useRef<AudioContext | null>(null);
  const previousMode = useRef(presentation?.audience);
  const [unlocked, setUnlocked] = useState(false);
  const [seasons, setSeasons] = useState<Season[]>([]);
  const previous = useRef(snapshot);
  const teleopPlayed = useRef(false);
  useEffect(() => {
    fetch("/api/v1/seasons")
      .then((response) => response.json())
      .then((data) => setSeasons(data.seasons))
      .catch(() => {});
  }, []);
  useEffect(() => {
    const before = previous.current;
    previous.current = snapshot;
    if (!before || !snapshot) return;
    let file = "";
    if (before.state !== "running" && snapshot.state === "running") {
      teleopPlayed.current = false;
      if (snapshot.phase === "auto") file = "Start Auto_normalized.wav";
    }
    if (snapshot.state === "running" && before.phase !== snapshot.phase) {
      const kind = seasons
        .find((season) => season.info.id === match?.score?.seasonId)
        ?.phases.find((phase) => phase.name === snapshot.phase)?.kind;
      if (kind === "teleop" && !teleopPlayed.current) {
        teleopPlayed.current = true;
        file = "Start Teleop_normalized.wav";
      }
      if (snapshot.phase === "endgame") file = "Start of End Game_normalized.wav";
    }
    if (before.state === "running" && snapshot.state === "post_match")
      file = snapshot.aborted ? "Match Pause_normalized.wav" : "Match End_normalized.wav";
    if (file && enabled && unlocked)
      (() => {
        if (audio.current) {
          audio.current.src = `/static/audio/${encodeURIComponent(file)}`;
          audio.current.play().catch(() => {});
        }
      })();
  }, [snapshot, match, seasons, enabled, unlocked]);
  useEffect(() => {
    const before = previousMode.current;
    previousMode.current = presentation?.audience;
    if (
      before &&
      before !== "results" &&
      presentation?.audience === "results" &&
      enabled &&
      unlocked &&
      context.current
    ) {
      const oscillator = context.current.createOscillator();
      const volume = context.current.createGain();
      oscillator.frequency.value = 660;
      volume.gain.value = 0.12;
      oscillator.connect(volume);
      volume.connect(context.current.destination);
      oscillator.start();
      oscillator.stop(context.current.currentTime + 0.18);
    }
  }, [presentation, enabled, unlocked]);
  return enabled && !unlocked ? (
    <button
      className="sound-unlock"
      onClick={() => {
        audio.current = new Audio(
          "data:audio/wav;base64,UklGRiYAAABXQVZFZm10IBAAAAABAAEAQB8AAEAfAAABAAgAZGF0YQIAAACAgA==",
        );
        audio.current.play().catch(() => {});
        context.current = new AudioContext();
        context.current.resume().catch(() => {});
        setUnlocked(true);
      }}
    >
      Enable sound
    </button>
  ) : null;
}
