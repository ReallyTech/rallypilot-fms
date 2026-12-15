import { useEffect, useRef, useState } from "react";
import { ApiError, apiGet, apiSend } from "../../api";
import { askConfirm, Card, ErrorText, useAction } from "../../ui";
import "./schedule.css";
import { problemMessage } from "../../messages";
import { ScheduleTeamCheck } from "./scheduleTeams";
import { useTeamsRevision } from "./teamsRevision";
import { useField } from "../../field";
import { SideScores, useAllianceSides } from "../../sides";

interface ScheduledMatch {
  key: string;
  number: number;
  teams: number[];
  scheduledTime: number;
}

/** A played match's result, from the operators' listing. */
interface MatchResult {
  key: string;
  type: string;
  winner?: string;
  latest?: { totals: { red: { score: number }; blue: { score: number } } };
}

/** This type's results by match key, kept current as matches post. */
function useMatchResults(matchType: string): Map<string, MatchResult> {
  const { resultsVersion } = useField();
  const [results, setResults] = useState<Map<string, MatchResult>>(new Map());
  useEffect(() => {
    let current = true;
    apiGet<{ matches: MatchResult[] }>("/api/v1/review/matches")
      .then((data) => {
        if (!current) return;
        setResults(new Map(data.matches.filter((entry) => entry.type === matchType && entry.winner).map((entry) => [entry.key, entry])));
      })
      .catch(() => undefined);
    return () => {
      current = false;
    };
  }, [matchType, resultsVersion]);
  return results;
}

/** A run of evenly spaced matches between a start and an end, like Cheesy Arena's schedule blocks. */
interface TimeBlock {
  start: string;
  end: string;
  cycleMinutes: number;
}

interface SavedPlan {
  matchesPerTeam: number | null;
  blocks: TimeBlock[];
}

const millisecondsPerMinute = 60000;
const secondsPerMinute = 60;
const defaultCycleMinutes = 7;
const matchTypeLabels: Record<string, string> = { practice: "練習賽", qualification: "資格賽" };

/** How many matches fit in a block: every start that still leaves a full cycle before the end. */
function blockCapacity(block: TimeBlock): number {
  const start = new Date(block.start).getTime();
  const end = new Date(block.end).getTime();
  if (!Number.isFinite(start) || !Number.isFinite(end) || end <= start || block.cycleMinutes <= 0) return 0;
  return Math.floor((end - start) / (block.cycleMinutes * millisecondsPerMinute));
}

/** What is wrong with a time block, by field, shown beside the field until it is fixed. */
function blockProblems(block: TimeBlock): { start?: string; end?: string; cycle?: string } {
  const start = new Date(block.start).getTime();
  const end = new Date(block.end).getTime();
  return {
    start: Number.isFinite(start) ? undefined : "請填開始時間",
    end: !Number.isFinite(end) ? "請填結束時間" : Number.isFinite(start) && end <= start ? "結束要晚於開始" : undefined,
    cycle: block.cycleMinutes > 0 ? undefined : "週期要大於 0",
  };
}

function loadPlan(storageKey: string): SavedPlan {
  try {
    const stored = JSON.parse(localStorage.getItem(storageKey) || "null") as SavedPlan | null;
    if (stored && Array.isArray(stored.blocks)) return stored;
  } catch {
    // A plan from an older page layout is simply started over.
  }
  return { matchesPerTeam: null, blocks: [{ start: "", end: "", cycleMinutes: defaultCycleMinutes }] };
}

/**
 * Builds a practice or qualification schedule from time blocks: the parameters on the
 * left, the generated matches in the middle and each team's first match on the right.
 */
export function ScheduleBuilder({
  matchType,
  teamCount,
  allianceSize,
}: {
  matchType: string;
  teamCount: number;
  allianceSize: number;
}) {
  const storageKey = `schedule-plan-${matchType}`;
  const [plan, setPlan] = useState<SavedPlan>(() => loadPlan(storageKey));
  const [matches, setMatches] = useState<ScheduledMatch[]>([]);
  const [metrics, setMetrics] = useState<Record<string, number>>({});
  const [teams, setTeams] = useState<number[]>([]);
  const { busy, error, run } = useAction();
  const results = useMatchResults(matchType);
  const { match: onField } = useField();
  const loadedKey = onField?.match?.key;
  const { sides } = useAllianceSides(false);
  // The next match is the first without a result, unless one is on the field.
  const nextKey = matches.find((entry) => entry.key === loadedKey)?.key ?? matches.find((entry) => !results.has(entry.key))?.key;
  const tableWrap = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const row = nextKey ? tableWrap.current?.querySelector<HTMLElement>(`[data-key="${nextKey}"]`) : null;
    row?.scrollIntoView({ block: "center" });
  }, [nextKey]);
  // A schedule with results is kept: regenerating would lose them.
  const played = results.size > 0;

  useEffect(() => {
    try {
      localStorage.setItem(storageKey, JSON.stringify(plan));
    } catch {
      // The plan still works for this visit without storage.
    }
  }, [storageKey, plan]);

  const refresh = async () => {
    const [result, listed] = await Promise.all([
      apiGet<{ matches: ScheduledMatch[]; metrics: Record<string, number> }>(`/api/v1/setup/matches?type=${matchType}`),
      apiGet<{ teams: { number: number }[] }>("/api/v1/teams"),
    ]);
    setMatches(result.matches);
    setMetrics(result.metrics);
    setTeams(listed.teams.map((team) => team.number));
  };
  // Adding a team elsewhere on the page can leave it out of this schedule.
  const teamsRevision = useTeamsRevision();
  useEffect(() => {
    void run(refresh);
    // The schedule is read once per match type and team change; generating refreshes it.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [matchType, teamsRevision]);

  const teamsPerMatch = allianceSize * 2;
  const capacity = plan.blocks.reduce((total, block) => total + blockCapacity(block), 0);
  const mostPerTeam = teamCount > 0 ? Math.floor((capacity * teamsPerMatch) / teamCount) : 0;
  const matchesPerTeam = plan.matchesPerTeam ?? mostPerTeam;
  const neededMatches = teamCount > 0 ? Math.ceil((teamCount * matchesPerTeam) / teamsPerMatch) : 0;
  const spareMatches = capacity - neededMatches;
  const matchesForOneMore =
    teamCount > 0 ? Math.max(0, Math.ceil((teamCount * (matchesPerTeam + 1)) / teamsPerMatch) - capacity) : 0;

  const updateBlock = (index: number, fields: Partial<TimeBlock>) =>
    setPlan({
      ...plan,
      blocks: plan.blocks.map((block, position) => (position === index ? { ...block, ...fields } : block)),
    });

  function addBlock() {
    const last = plan.blocks[plan.blocks.length - 1];
    setPlan({
      ...plan,
      blocks: [...plan.blocks, { start: last?.end ?? "", end: "", cycleMinutes: last?.cycleMinutes ?? defaultCycleMinutes }],
    });
  }

  // Why the schedule cannot be generated as the form stands; it goes away once fixed.
  const blocked =
    plan.blocks.some((block) => Object.values(blockProblems(block)).some(Boolean))
      ? "先修正標出的時段欄位"
      : matchesPerTeam < 1
        ? "每隊場數至少 1 場"
        : spareMatches < 0
          ? `時段只排得下 ${capacity} 場，需要 ${neededMatches} 場`
          : "";

  function generate() {
    void run(async () => {
      const blocks = plan.blocks
        .filter((block) => blockCapacity(block) > 0)
        .map((block) => ({
          start: new Date(block.start).toISOString(),
          numMatches: blockCapacity(block),
          spacingSecs: Math.round(block.cycleMinutes * secondsPerMinute),
        }));
      if (blocks.length === 0) throw new ApiError(422, "請至少設定一個有開始和結束時間的時段");
      if (matches.length > 0 && !await askConfirm(`重新產生會取代目前的 ${matches.length} 場${matchTypeLabels[matchType]}，確定？`)) {
        return;
      }
      await apiSend("POST", "/api/v1/schedule/generate", {
        type: matchType,
        matchesPerTeam,
        seed: Date.now(),
        blocks,
      });
      await refresh();
    });
  }

  function importCsv(file: File) {
    void run(async () => {
      const response = await fetch(`/api/v1/schedule/import?type=${matchType}&matchesPerTeam=${matchesPerTeam}`, {
        method: "POST",
        body: file,
        credentials: "same-origin",
      });
      if (!response.ok) {
        const problem = await response.json().catch(() => null);
        throw new ApiError(response.status, problemMessage(problem, "匯入失敗"));
      }
      await refresh();
    });
  }

  const problems = plan.blocks.map(blockProblems);
  const firstMatches = firstMatchPerTeam(matches);
  const restGaps = gapsBetweenMatches(matches);

  return (
    <div className="schedule-builder">
      <Card title="排程參數">
        {plan.blocks.map((block, index) => (
          <fieldset key={index} className="time-block">
            <legend>時段 {index + 1}</legend>
            <label>
              開始
              <input
                type="datetime-local"
                value={block.start}
                aria-invalid={problems[index].start ? true : undefined}
                onChange={(event) => updateBlock(index, { start: event.target.value })}
              />
              {problems[index].start && <span className="warning">{problems[index].start}</span>}
            </label>
            <label>
              結束
              <input
                type="datetime-local"
                value={block.end}
                aria-invalid={problems[index].end ? true : undefined}
                onChange={(event) => updateBlock(index, { end: event.target.value })}
              />
              {problems[index].end && <span className="warning">{problems[index].end}</span>}
            </label>
            <label>
              週期（分）
              <input
                type="number"
                min="1"
                step="0.5"
                value={block.cycleMinutes}
                aria-invalid={problems[index].cycle ? true : undefined}
                onChange={(event) => updateBlock(index, { cycleMinutes: Number(event.target.value) })}
              />
              {problems[index].cycle && <span className="warning">{problems[index].cycle}</span>}
            </label>
            <div className="block-footer">
              <span className="muted">可排 {blockCapacity(block)} 場</span>
              {plan.blocks.length > 1 && (
                <button
                  type="button"
                  className="secondary small"
                  onClick={() => setPlan({ ...plan, blocks: plan.blocks.filter((_, position) => position !== index) })}
                >
                  移除
                </button>
              )}
            </div>
          </fieldset>
        ))}
        <button type="button" className="secondary small" onClick={addBlock}>
          新增時段
        </button>
        <p className="muted">時段之間的空檔就是休息或午餐。</p>
        <label>
          每隊場數
          <input
            type="number"
            min="1"
            value={matchesPerTeam}
            onChange={(event) => setPlan({ ...plan, matchesPerTeam: Number(event.target.value) || null })}
          />
        </label>
        <dl className="schedule-figures">
          <dt>隊伍</dt>
          <dd>{teamCount}</dd>
          <dt>時段可排</dt>
          <dd>{capacity} 場</dd>
          <dt>需要</dt>
          <dd>{neededMatches} 場</dd>
          <dt>多出</dt>
          <dd className={spareMatches < 0 ? "error" : undefined}>{spareMatches} 場</dd>
          <dt>每隊再多一場還差</dt>
          <dd>{matchesForOneMore} 場</dd>
        </dl>
        <button disabled={busy || played || Boolean(blocked) || teamCount < teamsPerMatch} onClick={generate}>
          {busy ? "處理中…" : matches.length > 0 ? "重新產生賽程" : "產生賽程"}
        </button>
        {blocked && !played && <p className="warning">{blocked}</p>}
        <label>
          或匯入 CSV（沿用上方每隊場數）
          <input
            type="file"
            accept=".csv,text/csv"
            disabled={busy || played}
            onChange={(event) => {
              const file = event.target.files?.[0];
              if (file) importCsv(file);
              event.target.value = "";
            }}
          />
        </label>
        {played ? (
          <p className="warning">已有 {results.size} 場成績，這個賽程不能再重新產生或匯入。</p>
        ) : (
          <p className="muted">有比賽成績後就不能重新產生。重新產生後需要再次啟用。</p>
        )}
        <ErrorText>{error}</ErrorText>
      </Card>

      <Card title={`${matchTypeLabels[matchType] ?? ""}賽程（${matches.length} 場）`}>
        <ScheduleTeamCheck teams={teams} matches={matches} label={matchTypeLabels[matchType] ?? ""} />
        {matches.length > 0 && (
          <ScheduleQuality
            metrics={metrics}
            matchCount={matches.length}
            teamCount={teamCount}
            teamsPerMatch={teamsPerMatch}
            rest={restGaps}
          />
        )}
        <div className="table-wrap schedule-table" ref={tableWrap}>
          <table>
            <thead>
              <tr>
                <th>場次</th>
                <th>時間／比分</th>
                <th>紅 1</th>
                <th>紅 2</th>
                <th>紅 3</th>
                <th>藍 1</th>
                <th>藍 2</th>
                <th>藍 3</th>
              </tr>
            </thead>
            <tbody>
              {matches.length === 0 && (
                <tr>
                  <td colSpan={8} className="muted">
                    尚未產生
                  </td>
                </tr>
              )}
              {matches.map((match) => {
                const result = results.get(match.key);
                const rowClass = result ? "schedule-done" : match.key === nextKey ? "schedule-next" : undefined;
                return (
                  <tr key={match.key} data-key={match.key} className={rowClass}>
                    <td>{match.number}</td>
                    <td>
                      {result?.latest ? (
                        <SideScores sides={sides} red={result.latest.totals.red.score} blue={result.latest.totals.blue.score} />
                      ) : match.key === nextKey ? (
                        <>
                          <span className="badge warn">{match.key === loadedKey ? "場上" : "下一場"}</span>{" "}
                          {formatScheduledTime(match.scheduledTime)}
                        </>
                      ) : (
                        formatScheduledTime(match.scheduledTime)
                      )}
                    </td>
                    {match.teams.map((team, index) => (
                      <td key={index} className={index < 3 ? "red-text" : "blue-text"}>
                        {team || "—"}
                      </td>
                    ))}
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </Card>

      <Card title="各隊第一場">
        <div className="table-wrap schedule-table">
          <table>
            <thead>
              <tr>
                <th>隊伍</th>
                <th>場次</th>
                <th>時間</th>
              </tr>
            </thead>
            <tbody>
              {firstMatches.map((entry) => (
                <tr key={entry.team}>
                  <td>{entry.team}</td>
                  <td>{entry.number}</td>
                  <td>{formatScheduledTime(entry.scheduledTime)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Card>
    </div>
  );
}

function formatScheduledTime(seconds: number): string {
  if (!seconds) return "—";
  return new Date(seconds * 1000).toLocaleString("zh-TW", {
    month: "numeric",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  });
}

function firstMatchPerTeam(matches: ScheduledMatch[]) {
  const first = new Map<number, ScheduledMatch>();
  for (const match of matches) {
    for (const team of match.teams) {
      if (team && !first.has(team)) first.set(team, match);
    }
  }
  return [...first.entries()]
    .sort(([firstTeam], [secondTeam]) => firstTeam - secondTeam)
    .map(([team, match]) => ({ team, number: match.number, scheduledTime: match.scheduledTime }));
}

/** The fewest and average matches a team sits out between two of its own. */
/**
 * The schedule's quality in plain words. Repeats are counted as matches together,
 * not as extra meetings, and the two problems a volunteer would notice on the day,
 * a team with no rest and teams that never meet, are called out.
 */
function ScheduleQuality({
  metrics,
  matchCount,
  teamCount,
  teamsPerMatch,
  rest,
}: {
  metrics: Record<string, number>;
  matchCount: number;
  teamCount: number;
  teamsPerMatch: number;
  rest: { shortest: number; average: string };
}) {
  const neverMet = metrics.never_met_pairs ?? 0;
  const backToBack = metrics.back_to_back ?? 0;
  // Each match a team plays puts it beside teamsPerMatch - 1 others, so with
  // enough matches every pair could meet and one that never does is worth fixing.
  const perTeam = teamCount > 0 ? Math.floor((matchCount * teamsPerMatch) / teamCount) : 0;
  const allCouldMeet = perTeam * (teamsPerMatch - 1) >= teamCount - 1;
  return (
    <>
      <p className="muted">
        同一對隊伍最多同隊 {(metrics.max_partner_repeats ?? 0) + 1} 場、最多對戰 {(metrics.max_opponent_repeats ?? 0) + 1} 場 ·
        每隊紅方與藍方場數最多差 {metrics.max_color_imbalance ?? 0} 場 · 每隊各站位場數最多差{" "}
        {metrics.max_station_imbalance ?? 0} 場 · 代理場次 {metrics.surrogate_slots ?? 0} · 最短休息 {rest.shortest} 場 ·
        平均休息 {rest.average} 場
      </p>
      {backToBack > 0 && (
        <p className="warning">
          有 {backToBack} 次隊伍連續上場、中間沒有休息。隊伍少時這是讓所有隊伍都能同場的代價。
        </p>
      )}
      {neverMet > 0 &&
        (allCouldMeet ? (
          <p className="warning">有 {neverMet} 對隊伍整個賽程都不會同場，建議重新產生。</p>
        ) : (
          <p className="muted">有 {neverMet} 對隊伍整個賽程不會同場；以這個隊數和場數，無法讓每對隊伍都同場。</p>
        ))}
    </>
  );
}

function gapsBetweenMatches(matches: ScheduledMatch[]): { shortest: number; average: string } {
  const appearances = new Map<number, number[]>();
  matches.forEach((match, index) =>
    match.teams.filter(Boolean).forEach((team) => appearances.set(team, [...(appearances.get(team) ?? []), index])),
  );
  const gaps = [...appearances.values()].flatMap((indices) =>
    indices.slice(1).map((value, position) => value - indices[position] - 1),
  );
  if (gaps.length === 0) return { shortest: 0, average: "0" };
  return {
    shortest: Math.min(...gaps),
    average: (gaps.reduce((total, gap) => total + gap, 0) / gaps.length).toFixed(1),
  };
}
