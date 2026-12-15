import { useCallback, useEffect, useState, type FormEvent } from "react";
import { ApiError, apiGet, apiSend, importTbaTeams } from "../../api";
import { askConfirm, Card, ErrorText, useAction } from "../../ui";
import { announceTeamsChanged, useTeamsRevision } from "./teamsRevision";
import { ScheduleTeamCheck } from "./scheduleTeams";
import { TeamCsvImport } from "./Wizard";
import "./teams.css";
import { translate } from "../../messages";

/** A team's full record, as the server keeps it. Saving sends every field back. */
export interface TeamRecord {
  number: number;
  name: string;
  nickname?: string;
  schoolName?: string;
  city?: string;
  stateProv?: string;
  country?: string;
  robotName?: string;
  rookieYear?: number;
}

const largestTeamNumber = 25599;

const teamFields: { key: Exclude<keyof TeamRecord, "number" | "rookieYear">; label: string }[] = [
  { key: "name", label: "隊名" },
  { key: "nickname", label: "簡稱" },
  { key: "schoolName", label: "學校" },
  { key: "city", label: "城市" },
  { key: "stateProv", label: "州／省" },
  { key: "country", label: "國家" },
  { key: "robotName", label: "機器人名稱" },
];

/**
 * The team list on the left and the chosen team's details on the right; adding
 * teams sits below the details. Every save sends whole records, so details from
 * TBA or typed in by hand are never dropped by a later save.
 */
export function TeamsManager() {
  const [teams, setTeams] = useState<TeamRecord[]>([]);
  const [selected, setSelected] = useState<number | null>(null);
  const [qualification, setQualification] = useState<{ teams: number[] }[]>([]);
  const { error, run } = useAction();

  const refresh = useCallback(async () => {
    const [data, schedule] = await Promise.all([
      apiGet<{ teams: TeamRecord[] }>("/api/v1/teams"),
      // A team added after the schedule was made is not in it.
      apiGet<{ matches: { teams: number[] }[] }>("/api/v1/setup/matches?type=qualification").catch(() => ({
        matches: [],
      })),
    ]);
    setTeams(data.teams);
    setQualification(schedule.matches);
    return data.teams;
  }, []);
  // A CSV import elsewhere on the page also changes the list.
  const teamsRevision = useTeamsRevision();
  useEffect(() => {
    void run(refresh);
  }, [run, refresh, teamsRevision]);

  const chosen = teams.find((team) => team.number === selected) ?? null;

  return (
    <div className="split-layout">
      <section className="card split-main teams-list">
        <h2>隊伍（{teams.length}）</h2>
        <ErrorText>{error}</ErrorText>
        <ScheduleTeamCheck teams={teams.map((team) => team.number)} matches={qualification} label="資格賽" />
        {teams.length === 0 ? (
          <p className="muted">還沒有隊伍，從右邊新增。</p>
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>隊號</th>
                  <th>隊名</th>
                  <th>學校</th>
                  <th>地點</th>
                  <th>創隊</th>
                </tr>
              </thead>
              <tbody>
                {teams.map((team) => (
                  <tr
                    key={team.number}
                    className={team.number === selected ? "selected" : undefined}
                    onClick={() => setSelected(team.number)}
                  >
                    <td>
                      <button type="button" className="link-button" onClick={() => setSelected(team.number)}>
                        {team.number}
                      </button>
                    </td>
                    <td>{team.nickname || team.name}</td>
                    <td>{team.schoolName}</td>
                    <td>{[team.city, team.stateProv, team.country].filter(Boolean).join("，")}</td>
                    <td>{team.rookieYear || ""}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
      <div className="split-side">
        {chosen ? (
          <TeamEditor
            key={chosen.number}
            team={chosen}
            onSaved={() => void run(refresh)}
            onRemoved={() => {
              setSelected(null);
              void run(refresh);
            }}
          />
        ) : (
          <Card title="隊伍資料">
            <p className="muted">點左邊的隊伍來編輯它的資料。</p>
          </Card>
        )}
        <AddTeams teams={teams} onAdded={() => void run(refresh)} />
        <TeamCsvImport />
      </div>
    </div>
  );
}

function TeamEditor({ team, onSaved, onRemoved }: { team: TeamRecord; onSaved: () => void; onRemoved: () => void }) {
  const [draft, setDraft] = useState<TeamRecord>(team);
  const [message, setMessage] = useState("");
  const { error, busy, run } = useAction();
  const changed = JSON.stringify(draft) !== JSON.stringify(team);

  function save(event: FormEvent) {
    event.preventDefault();
    setMessage("");
    void run(async () => {
      await apiSend("POST", "/api/v1/teams", { teams: [draft] });
      setMessage("已儲存");
      onSaved();
    });
  }

  async function refreshFromTba() {
    if (!await askConfirm(`用 TBA 的資料取代 ${team.number} 目前的隊伍資料？`)) return;
    setMessage("");
    void run(async () => {
      const result = await importTbaTeams({ teams: [team.number], overwrite: true });
      const outcome = result.teams[0];
      if (outcome?.error) throw new ApiError(422, translate(outcome.error));
      setMessage(outcome?.updated ? "已從 TBA 更新" : "TBA 沒有新的資料");
      onSaved();
    });
  }

  async function remove() {
    if (!await askConfirm(`確定移除隊伍 ${team.number}？有賽程後就不能移除。`)) return;
    void run(async () => {
      await apiSend("DELETE", `/api/v1/teams/${team.number}`);
      announceTeamsChanged();
      onRemoved();
    });
  }

  return (
    <Card title={`隊伍 ${team.number}`}>
      <form className="team-editor" onSubmit={save}>
        {teamFields.map(({ key, label }) => (
          <label key={key} className="settings-field">
            <span>{label}</span>
            <input value={draft[key] ?? ""} onChange={(event) => setDraft({ ...draft, [key]: event.target.value })} />
          </label>
        ))}
        <label className="settings-field">
          <span>創隊年份</span>
          <input
            type="number"
            min="1992"
            value={draft.rookieYear || ""}
            onChange={(event) => setDraft({ ...draft, rookieYear: Number(event.target.value) || 0 })}
          />
        </label>
        <div className="actions">
          <button disabled={busy || !changed}>儲存</button>
          <button type="button" className="secondary" disabled={busy} onClick={refreshFromTba}>
            從 TBA 更新
          </button>
          <button type="button" className="secondary" disabled={busy} onClick={remove}>
            移除隊伍
          </button>
        </div>
        {message && (
          <p role="status" className="ok-text">
            {message}
          </p>
        )}
        <ErrorText>{error}</ErrorText>
      </form>
    </Card>
  );
}

/**
 * Adds teams one per line as "number name". A number already on the list only
 * changes its name; its other details stay.
 */
function AddTeams({ teams, onAdded }: { teams: TeamRecord[]; onAdded: () => void }) {
  const [text, setText] = useState("");
  const [message, setMessage] = useState("");
  const { error, busy, run } = useAction();

  function add(event: FormEvent) {
    event.preventDefault();
    setMessage("");
    void run(async () => {
      const entries = parseTeamLines(text);
      const existing = new Map(teams.map((team) => [team.number, team]));
      const records = entries.map(({ number, name }) => {
        const current = existing.get(number);
        return current ? { ...current, name: name || current.name } : { number, name };
      });
      await apiSend("POST", "/api/v1/teams", { teams: records });
      const added = entries.map((entry) => entry.number).filter((number) => !existing.has(number));
      let downloaded = "";
      const settings = await apiGet<{ downloadTeamInfo: boolean }>("/api/v1/event");
      if (settings.downloadTeamInfo && added.length > 0) {
        // Only new teams: details someone typed in for an existing team stay as they are.
        const imported = await importTbaTeams({ teams: added, overwrite: false });
        const updated = imported.teams.filter((team) => team.updated).length;
        downloaded = `，從 TBA 下載 ${updated} / ${added.length} 隊的資料`;
      }
      setText("");
      setMessage(`新增 ${added.length} 隊、更新 ${entries.length - added.length} 隊${downloaded}`);
      announceTeamsChanged();
      onAdded();
    });
  }

  return (
    <Card title="新增隊伍">
      <form className="stack" onSubmit={add}>
        <label>
          每行一隊：隊號，後面可接隊名
          <textarea
            rows={6}
            value={text}
            placeholder={"254 The Cheesy Poofs\n1678"}
            onChange={(event) => setText(event.target.value)}
          />
        </label>
        <button disabled={busy || !text.trim()}>新增</button>
      </form>
      {message && (
        <p role="status" className="ok-text">
          {message}
        </p>
      )}
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}

function parseTeamLines(text: string): { number: number; name: string }[] {
  const failures: string[] = [];
  const seen = new Set<number>();
  const entries: { number: number; name: string }[] = [];
  text.split("\n").forEach((line, index) => {
    const trimmed = line.trim();
    if (!trimmed) return;
    const match = /^(\d+)(?:[\s,]+(.*))?$/.exec(trimmed);
    const number = Number(match?.[1]);
    if (!match || number < 1 || number > largestTeamNumber || seen.has(number)) {
      failures.push(`第 ${index + 1} 行：隊號格式、範圍或重複錯誤`);
      return;
    }
    seen.add(number);
    entries.push({ number, name: (match[2] ?? "").trim() });
  });
  if (failures.length > 0) throw new ApiError(422, failures.join("；"));
  if (entries.length === 0) throw new ApiError(422, "沒有要新增的隊伍");
  return entries;
}
