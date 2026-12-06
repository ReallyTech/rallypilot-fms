/** The parts of a match its name is built from. */
export interface NamedMatch {
  label: string;
  type?: string;
  redSeed?: number;
  blueSeed?: number;
}

/**
 * A match's name for operators. A playoff label such as M7 says nothing about who
 * plays, so the alliance numbers follow it, or 待定 until the bracket decides them.
 */
export function matchName(match: NamedMatch): string {
  if (match.type !== "playoff") return match.label;
  const seed = (value?: number) => (value ? String(value) : "待定");
  return `${match.label}・聯盟 ${seed(match.redSeed)} vs ${seed(match.blueSeed)}`;
}
