/**
 * Warns when the team list and a generated schedule disagree, such as a team
 * added after the schedule was made: it plays no match until the schedule is
 * generated again.
 */
export function ScheduleTeamCheck({
  teams,
  matches,
  label,
}: {
  teams: number[];
  matches: { teams: number[] }[];
  label: string;
}) {
  if (matches.length === 0 || teams.length === 0) return null;
  const scheduled = new Set(matches.flatMap((match) => match.teams));
  const listed = new Set(teams);
  const missing = teams.filter((team) => !scheduled.has(team));
  const removed = [...scheduled].filter((team) => team > 0 && !listed.has(team)).sort((a, b) => a - b);
  if (missing.length === 0 && removed.length === 0) return null;
  return (
    <div className="warning">
      {missing.length > 0 && (
        <p>
          有 {missing.length} 隊不在{label}賽程裡：{missing.join("、")}。重新產生{label}賽程才會排入。
        </p>
      )}
      {removed.length > 0 && (
        <p>
          {label}賽程裡有已不在隊伍名單的隊伍：{removed.join("、")}。重新產生{label}賽程才會移除。
        </p>
      )}
      <p className="muted">有比賽成績後就不能重新產生。</p>
    </div>
  );
}
