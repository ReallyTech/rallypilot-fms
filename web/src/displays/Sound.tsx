import { useEffect, useRef, useState } from "react";
import { useAudienceMode, usePlaySound } from "./topics";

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
  const presentation = useAudienceMode();
  const [unlocked, setUnlocked] = useState(false);
  const player = useRef<HTMLAudioElement | null>(null);
  const toneContext = useRef<AudioContext | null>(null);
  const previousMode = useRef(presentation?.audience);
  usePlaySound((event) => {
    const file = sounds[event.sound];
    if (enabled && unlocked && file && player.current) {
      player.current.src = `/static/audio/${encodeURIComponent(file)}`;
      player.current.play().catch(() => undefined);
    }
  });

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
