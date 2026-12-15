/** The parts of a match its name is built from. */
export interface NamedMatch {
  label: string;
  type?: string;
  redSeed?: number;
  blueSeed?: number;
}

const fieldMatchTypes: Record<string, string> = {
  test: "測試賽",
  practice: "練習賽",
  qualification: "資格賽",
  playoff: "聯盟賽",
};

/** What the field calls a match before the schedule names it, such as 資格賽 #3. */
export function fieldMatchLabel(type: string | undefined, number: number | undefined): string {
  if (!type) return "未載入比賽";
  return `${fieldMatchTypes[type] ?? type}${number ? ` #${number}` : ""}`;
}

/** The field's states in words. */
export const fieldStateLabels: Record<string, string> = {
  idle: "未載入比賽",
  pre_start: "等待開賽",
  running: "比賽中",
  post_match: "比賽結束",
};

/**
 * A match's name for operators. A playoff label such as M7 says nothing about who
 * plays, so the alliance numbers follow it, or 待定 until the bracket decides them.
 */
export function matchName(match: NamedMatch): string {
  if (match.type !== "playoff") return match.label;
  const seed = (value?: number) => (value ? String(value) : "待定");
  return `${match.label}・聯盟 ${seed(match.redSeed)} vs ${seed(match.blueSeed)}`;
}
