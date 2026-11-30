import { useCallback, useEffect, useState } from "react";
import { apiGet } from "../../api";
import { useField } from "../../field";
import { Link } from "../../router";
import { Card, ErrorText, useAction } from "../../ui";
import { PlayoffScheduleDialog } from "../alliance/PlayoffScheduleDialog";

interface PlayoffMatch {
  key: string;
  label: string;
  scheduledTime?: number;
  hidden?: boolean;
  winner?: string;
  redSeed?: number;
  blueSeed?: number;
  number?: number;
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

/**
 * A match still hidden once both alliances are known is a spare one, such as a
 * third final, played only if the series is not yet decided. Before that, the
 * alliance columns already say who plays is undecided.
 */
function matchStatus(match: PlayoffMatch) {
  if (match.winner) return "已完成";
  if (match.hidden && match.redSeed && match.blueSeed) return <span className="muted">必要時進行</span>;
  return "";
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

  return (
    <Card title="聯盟賽賽程">
      {matches.length === 0 ? (
        <p className="muted">
          還沒有聯盟賽賽程。在<Link href="/alliance/selection">聯盟選擇</Link>頁儲存聯盟後設定 M1 的開始時間，就會建立。
        </p>
      ) : (
        <div className="table-wrap">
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
              {matches.flatMap((match) => {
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
