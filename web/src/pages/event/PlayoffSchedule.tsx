import { useCallback, useEffect, useState } from "react";
import { apiGet } from "../../api";
import { useField } from "../../field";
import { tiebreakText } from "../../playoffOutcome";
import { Link } from "../../router";
import { Card, ErrorText, useAction } from "../../ui";
import { PlayoffScheduleDialog } from "../alliance/PlayoffScheduleDialog";
import "./schedule.css";

interface PlayoffMatch {
  key: string;
  label: string;
  scheduledTime?: number;
  hidden?: boolean;
  winner?: string;
  tiebreakReason?: string;
  redSeed?: number;
  blueSeed?: number;
  number?: number;
  setKey?: string;
  setMatch?: number;
}

interface PlannedBreak {
  beforeMatchKey: string;
  seconds: number;
  label: string;
}

const secondsPerMinute = 60;
const millisecondsPerSecond = 1000;

function clockTime(unixSeconds?: number): string {
  if (!unixSeconds) return "—";
  return new Date(unixSeconds * millisecondsPerSecond).toLocaleTimeString("zh-TW", {
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  });
}

const winnerNames: Record<string, string> = { red: "紅方勝", blue: "藍方勝", tie: "平手" };

function matchStatus(match: PlayoffMatch) {
  if (!match.winner) return "";
  const why = tiebreakText(match.winner, match.tiebreakReason);
  return (
    <>
      {winnerNames[match.winner] ?? "已完成"}
      {why && <small className="muted"> · {why}</small>}
    </>
  );
}

/**
 * The matches worth listing. A series is a best of one or of three, so its first
 * half, rounded up, is always played once its alliances are known; the rest is
 * listed only when the bracket needs it, such as a third final after 1–1. The
 * bracket marks those it needs as not hidden.
 */
function listedMatches(matches: PlayoffMatch[]): PlayoffMatch[] {
  const setSizes = new Map<string, number>();
  for (const match of matches) setSizes.set(match.setKey ?? match.key, (setSizes.get(match.setKey ?? match.key) ?? 0) + 1);
  return matches.filter((match) => {
    if (!match.hidden) return true;
    const alliancesKnown = Boolean(match.redSeed && match.blueSeed);
    const alwaysPlayed = (match.setMatch ?? 1) <= Math.ceil((setSizes.get(match.setKey ?? match.key) ?? 1) / 2);
    return !alliancesKnown && alwaysPlayed;
  });
}

/** The final is a best of three. */
const finalWinsNeeded = 2;

/** The seed that won the final, once one side has won the series. */
function championSeed(matches: PlayoffMatch[]): number | undefined {
  const finals = matches.filter((match) => match.setKey === "f1" && match.winner);
  const wins = { red: 0, blue: 0 };
  for (const match of finals) if (match.winner === "red" || match.winner === "blue") wins[match.winner]++;
  const needed = finalWinsNeeded;
  const last = finals[finals.length - 1];
  if (wins.red >= needed) return last?.redSeed;
  if (wins.blue >= needed) return last?.blueSeed;
  return undefined;
}

/**
 * The playoff schedule built after alliance selection: every match with its time,
 * and the planned breaks between them. Times can be set again until a playoff
 * match has been played.
 */
export function PlayoffSchedule({ canEdit }: { canEdit: boolean }) {
  const [matches, setMatches] = useState<PlayoffMatch[]>([]);
  const [breaks, setBreaks] = useState<PlannedBreak[]>([]);
  const [dialogOpen, setDialogOpen] = useState(false);
  const { error, run } = useAction();
  // The bracket fills in as playoff results post.
  const { resultsVersion } = useField();

  const refresh = useCallback(async () => {
    const [listed, planned] = await Promise.all([
      apiGet<{ matches: PlayoffMatch[] }>("/api/v1/matches?type=playoff"),
      apiGet<{ breaks: PlannedBreak[] }>("/api/v1/planned-breaks").catch(() => ({ breaks: [] })),
    ]);
    setMatches([...listed.matches].sort((first, second) => (first.number ?? 0) - (second.number ?? 0)));
    setBreaks(planned.breaks);
  }, []);
  useEffect(() => {
    void run(refresh);
  }, [run, refresh, resultsVersion]);

  const breakBefore = new Map(breaks.map((planned) => [planned.beforeMatchKey, planned]));
  const started = matches.some((match) => match.winner);
  const listed = listedMatches(matches);
  const champion = championSeed(matches);

  return (
    <Card title="聯盟賽賽程">
      {matches.length === 0 ? (
        <p className="muted">
          還沒有聯盟賽賽程。在<Link href="/alliance/selection">聯盟選擇</Link>頁儲存聯盟後設定 M1 的開始時間，就會建立。
        </p>
      ) : (
        <div className="table-wrap">
          {champion && <p className="playoff-champion">冠軍：聯盟 {champion}</p>}
          <table>
            <thead>
              <tr>
                <th>場次</th>
                <th>預定時間</th>
                <th>紅方</th>
                <th>藍方</th>
                <th>狀態</th>
              </tr>
            </thead>
            <tbody>
              {listed.flatMap((match) => {
                const planned = breakBefore.get(match.key);
                const rows = [];
                if (planned) {
                  rows.push(
                    <tr key={`${match.key}-break`} className="schedule-break-row">
                      <td colSpan={5}>
                        {planned.label}（{planned.seconds / secondsPerMinute} 分鐘）
                      </td>
                    </tr>,
                  );
                }
                rows.push(
                  <tr key={match.key}>
                    <td>{match.label}</td>
                    <td>{clockTime(match.scheduledTime)}</td>
                    <td className="red-text">{match.redSeed ? `聯盟 ${match.redSeed}` : "待定"}</td>
                    <td className="blue-text">{match.blueSeed ? `聯盟 ${match.blueSeed}` : "待定"}</td>
                    <td>{matchStatus(match)}</td>
                  </tr>,
                );
                return rows;
              })}
            </tbody>
          </table>
        </div>
      )}
      {canEdit && matches.length > 0 && (
        <div className="actions">
          <button
            className="secondary"
            disabled={started}
            title={started ? "聯盟賽已開始，不能重新設定" : undefined}
            onClick={() => setDialogOpen(true)}
          >
            重新設定時間
          </button>
          <Link href="/reports">列印賽程</Link>
        </div>
      )}
      <ErrorText>{error}</ErrorText>
      {dialogOpen && (
        <PlayoffScheduleDialog
          onClose={() => setDialogOpen(false)}
          onBuilt={() => {
            setDialogOpen(false);
            void run(refresh);
          }}
        />
      )}
    </Card>
  );
}
