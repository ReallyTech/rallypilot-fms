import { translateCode } from "./messages";

const sideNames: Record<string, string> = { red: "紅方", blue: "藍方" };

/**
 * Why a playoff match with a level score went to one side, in one sentence: for
 * example 「同分，依規則判紅方勝：自動期燃料分較多」. Empty when the score decided.
 * Pending says it will be decided this way once posted, for review screens.
 */
export function tiebreakText(winner: string | undefined, reason: string | undefined, pending = false): string {
  if (!reason || !winner || !sideNames[winner]) return "";
  const decided = pending ? "將判" : "判";
  return `同分，依規則${decided}${sideNames[winner]}勝：${translateCode(`tiebreak.${reason}`, {}, reason)}`;
}
