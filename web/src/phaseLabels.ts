/** Chinese names for the match phases a season reports, so the raw phase key never reaches the screen. */
const phaseLabels: Record<string, string> = {
  auto: "自動",
  pause: "暫停",
  teleop: "手動",
  transition_shift: "轉換",
  endgame: "終局",
};

const shiftPhase = /^shift_(\d+)$/;

/** Names a phase for operators, falling back to the season's own key for one this list does not know. */
export function phaseLabel(phase: string): string {
  const shift = shiftPhase.exec(phase);
  if (shift) return `Shift ${shift[1]}`;
  return phaseLabels[phase] ?? phase;
}
