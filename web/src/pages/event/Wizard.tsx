import { useEffect, useState } from "react";
import { ApiError, apiGet, apiSend } from "../../api";
import type { PageProps } from "../../routes";
import { Link, usePathname } from "../../router";
import { Card, ErrorText, useAction, can } from "../../ui";
import { SettingsPage, TeamsPage, PlayoffsPage } from "./EventPages";
import "./wizard.css";

const steps = [
  ["settings", "設定"],
  ["teams", "隊伍"],
  ["practice", "練習賽程"],
  ["qualification", "資格賽程"],
  ["activate", "啟用"],
  ["playoffs", "季後賽"],
  ["awards", "獎項"],
];
interface Match {
  key: string;
  number: number;
  teams: number[];
  scheduledTime: number;
}
export function Wizard({ user }: PageProps) {
  const pathname = usePathname();
  const step = pathname.split("/").pop() || "settings";
  const [teamCount, setTeamCount] = useState(0);
  const [allianceSize, setAllianceSize] = useState(3);
  const [loaded, setLoaded] = useState(false);
  const [failure, setFailure] = useState("");
  useEffect(() => {
    Promise.all([
      apiGet<{ teams: unknown[] }>("/api/v1/teams"),
      apiGet<{ teamsPerAlliance: number }>("/api/v1/event"),
    ])
      .then(([teams, settings]) => {
        setTeamCount(teams.teams.length);
        setAllianceSize(settings.teamsPerAlliance);
        setLoaded(true);
      })
      .catch(() => setFailure("無法載入精靈資料"));
  }, [pathname]);
  const reason = (key: string) =>
    !loaded
      ? "正在載入先決條件"
      : ["practice", "qualification"].includes(key) && teamCount < allianceSize * 2
        ? `請先新增至少 ${allianceSize * 2} 隊`
        : "";
  return (
    <div className="event-wizard">
      <nav aria-label="設定步驟">
        {steps.map(([key, label], index) => (
          <div key={key}>
            {reason(key) ? (
              <span aria-disabled="true">
                {index + 1}. {label}：{reason(key)}
              </span>
            ) : (
              <Link href={`/event/wizard/${key}`} aria-current={step === key ? "step" : undefined}>
                {index + 1}. {label}
              </Link>
            )}
          </div>
        ))}
      </nav>
      <div className="wizard-content">
        <ErrorText>{failure}</ErrorText>
        {reason(step) ? (
          <Card>{reason(step)}</Card>
        ) : (
          <>
            {["settings", "wizard"].includes(step) && (
              <>
                <SettingsPage />
                <LogoForm />
              </>
            )}
            {step === "teams" && (
              <>
                <TeamsPage />
                <TeamCsvImport />
                <RemoveTeam />
              </>
            )}
            {["practice", "qualification"].includes(step) && (
              <Schedule key={step} matchType={step} teamCount={teamCount} allianceSize={allianceSize} />
            )}
            {step === "activate" && <Activate />}
            {step === "playoffs" && (
              <>
                <Link href="/alliance/selection">前往聯盟選擇</Link>
                <PlayoffsPage />
              </>
            )}
            {step === "awards" && <Awards editable={can(user, "admin")} />}
          </>
        )}
      </div>
    </div>
  );
}
async function rawSend(method: string, url: string, body?: BodyInit) {
  const response = await fetch(url, { method, body, credentials: "same-origin" });
  if (!response.ok) {
    const problem = await response.json();
    throw new ApiError(422, problem.detail || "儲存失敗");
  }
  return response;
}
export function LogoForm() {
  const [revision, setRevision] = useState(0);
  const [failure, setFailure] = useState("");
  const [busy, setBusy] = useState(false);
  async function upload(file?: File) {
    if (!file) return;
    setBusy(true);
    setFailure("");
    try {
      await rawSend("POST", "/api/v1/event/logo", file);
      setRevision(Date.now());
    } catch (error) {
      setFailure(error instanceof Error ? error.message : "操作失敗");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Card title="活動標誌">
      <label>
        PNG 或 JPEG（最大 5 MB）
        <input
          type="file"
          accept="image/png,image/jpeg"
          disabled={busy}
          onChange={(event) => void upload(event.target.files?.[0])}
        />
      </label>
      <p>綠色區域在綠幕去背轉播中會消失。小圖不放大，保持比例並置中。</p>
      <div className="logo-previews">
        {["wide", "square"].map((variant) => (
          <img
            key={variant + revision}
            src={`/api/v1/event/logo/${variant}?revision=${revision}`}
            alt={`${variant} 標誌預覽`}
            onError={(event) => {
              event.currentTarget.hidden = true;
            }}
          />
        ))}
      </div>
      <button
        disabled={busy}
        onClick={() =>
          void rawSend("DELETE", "/api/v1/event/logo")
            .then(() => setRevision(Date.now()))
            .catch((error) => setFailure(error instanceof Error ? error.message : "操作失敗"))
        }
      >
        刪除標誌
      </button>
      <ErrorText>{failure}</ErrorText>
    </Card>
  );
}
interface Day {
  start: string;
  count: number;
}
interface Break {
  after: number;
  minutes: number;
  lunch: boolean;
}
export function Schedule({
  matchType,
  teamCount,
  allianceSize,
}: {
  matchType: string;
  teamCount: number;
  allianceSize: number;
}) {
  const storageKey = `wizard-${matchType}`;
  const saved = JSON.parse(localStorage.getItem(storageKey) || "null") as {
    perTeam: number;
    cycle: number;
    days: Day[];
    breaks: Break[];
  } | null;
  const [perTeam, setPerTeam] = useState(saved?.perTeam ?? 10);
  const [cycle, setCycle] = useState(saved?.cycle ?? 480);
  const [days, setDays] = useState<Day[]>(saved?.days ?? [{ start: "", count: 10 }]);
  const [breaks, setBreaks] = useState<Break[]>(saved?.breaks ?? []);
  const [matches, setMatches] = useState<Match[]>([]);
  const [metrics, setMetrics] = useState<Record<string, number>>({});
  const [failure, setFailure] = useState("");
  const { busy, error, run } = useAction();
  useEffect(() => {
    localStorage.setItem(storageKey, JSON.stringify({ perTeam, cycle, days, breaks }));
  }, [storageKey, perTeam, cycle, days, breaks]);
  const refresh = () =>
    apiGet<{ matches: Match[]; metrics: Record<string, number> }>(
      `/api/v1/setup/matches?type=${matchType}`,
    ).then((result) => {
      setMatches(result.matches);
      setMetrics(result.metrics);
    });
  useEffect(() => {
    refresh().catch(() => setFailure("無法載入賽程"));
  }, []);
  function blocks() {
    let number = 0;
    return days.flatMap((day) => {
      let start = new Date(day.start).getTime();
      if (!Number.isFinite(start) || day.count < 1) throw new ApiError(422, "請填寫每一天的開始時間與場次");
      const windows: { start: string; numMatches: number; spacingSecs: number }[] = [];
      for (let index = 0; index < day.count; index++) {
        number++;
        windows.push({ start: new Date(start).toISOString(), numMatches: 1, spacingSecs: cycle });
        start += cycle * 1000;
        for (const pause of breaks.filter((item) => item.after === number)) start += pause.minutes * 60000;
      }
      return windows;
    });
  }
  const appearances = new Map<number, number[]>();
  matches.forEach((match, index) =>
    match.teams
      .filter(Boolean)
      .forEach((team) => appearances.set(team, [...(appearances.get(team) || []), index])),
  );
  const gaps = [...appearances.values()].flatMap((indices) =>
    indices.slice(1).map((value, index) => value - indices[index] - 1),
  );
  return (
    <Card title={matchType === "practice" ? "練習賽程" : "資格賽程"}>
      <form
        className="stack"
        onSubmit={(event) => {
          event.preventDefault();
          setFailure("");
          void run(async () => {
            const result = await apiSend<{ matches: Match[] }>("POST", "/api/v1/schedule/generate", {
              type: matchType,
              matchesPerTeam: perTeam,
              seed: Date.now(),
              blocks: blocks(),
            });
            setMatches(result.matches);
            await refresh();
          });
        }}
      >
        <label>
          每隊場次
          <input
            type="number"
            min="1"
            value={perTeam}
            onChange={(event) => setPerTeam(Number(event.target.value))}
          />
        </label>
        <p>
          預計 {Math.ceil((teamCount * perTeam) / (2 * allianceSize))}{" "}
          場；每日場次總和須相符。有成績後不能重新產生。
        </p>
        <label>
          週期（秒）
          <input
            type="number"
            min="1"
            value={cycle}
            onChange={(event) => setCycle(Number(event.target.value))}
          />
        </label>
        {days.map((day, index) => (
          <fieldset key={index}>
            <legend>第 {index + 1} 天</legend>
            <label>
              開始日期與時間
              <input
                required
                type="datetime-local"
                value={day.start}
                onChange={(event) =>
                  setDays(
                    days.map((item, position) =>
                      position === index ? { ...item, start: event.target.value } : item,
                    ),
                  )
                }
              />
            </label>
            <label>
              場次
              <input
                type="number"
                min="1"
                value={day.count}
                onChange={(event) =>
                  setDays(
                    days.map((item, position) =>
                      position === index ? { ...item, count: Number(event.target.value) } : item,
                    ),
                  )
                }
              />
            </label>
            <button type="button" onClick={() => setDays(days.filter((_, position) => position !== index))}>
              移除日期
            </button>
          </fieldset>
        ))}
        <button type="button" onClick={() => setDays([...days, { start: "", count: 10 }])}>
          新增日期
        </button>
        {breaks.map((pause, index) => (
          <fieldset key={index}>
            <legend>休息 {index + 1}</legend>
            <label>
              在第幾場之後
              <input
                type="number"
                min="1"
                value={pause.after}
                onChange={(event) =>
                  setBreaks(
                    breaks.map((item, position) =>
                      position === index ? { ...item, after: Number(event.target.value) } : item,
                    ),
                  )
                }
              />
            </label>
            <label>
              休息分鐘
              <input
                type="number"
                min="1"
                value={pause.minutes}
                onChange={(event) =>
                  setBreaks(
                    breaks.map((item, position) =>
                      position === index ? { ...item, minutes: Number(event.target.value) } : item,
                    ),
                  )
                }
              />
            </label>
            <label>
              <input
                type="checkbox"
                checked={pause.lunch}
                onChange={(event) =>
                  setBreaks(
                    breaks.map((item, position) =>
                      position === index ? { ...item, lunch: event.target.checked } : item,
                    ),
                  )
                }
              />
              午餐
            </label>
            <button
              type="button"
              onClick={() => setBreaks(breaks.filter((_, position) => position !== index))}
            >
              移除休息
            </button>
          </fieldset>
        ))}
        <button type="button" onClick={() => setBreaks([...breaks, { after: 1, minutes: 30, lunch: false }])}>
          新增休息
        </button>
        <button disabled={busy}>產生／重新產生</button>
      </form>
      <label>
        匯入 CSV（沿用每隊場次設定）
        <input
          type="file"
          accept=".csv,text/csv"
          disabled={busy}
          onChange={(event) => {
            const file = event.target.files?.[0];
            if (file)
              void run(async () => {
                await rawSend(
                  "POST",
                  `/api/v1/schedule/import?type=${matchType}&matchesPerTeam=${perTeam}`,
                  file,
                );
                await refresh();
              });
          }}
        />
      </label>
      <ErrorText>{failure || error}</ErrorText>
      <p>
        品質：最大搭檔重複 {metrics.max_partner_repeats ?? 0}；最大對手重複{" "}
        {metrics.max_opponent_repeats ?? 0}；紅藍差 {metrics.max_color_imbalance ?? 0}；站位差{" "}
        {metrics.max_station_imbalance ?? 0}；代理場次 {metrics.surrogate_slots ?? 0}
      </p>
      <p>
        共 {matches.length} 場；最短休息 {gaps.length ? Math.min(...gaps) : 0} 場；平均休息{" "}
        {gaps.length ? (gaps.reduce((total, gap) => total + gap, 0) / gaps.length).toFixed(1) : 0} 場
      </p>
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>場次</th>
              <th>時間</th>
              <th>隊伍</th>
            </tr>
          </thead>
          <tbody>
            {matches.map((match) => (
              <tr key={match.key}>
                <td>{match.number}</td>
                <td>
                  {match.scheduledTime ? new Date(match.scheduledTime * 1000).toLocaleString() : "未指定"}
                </td>
                <td>{match.teams.filter(Boolean).join(" / ")}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Card>
  );
}
export function Activate() {
  const [levels, setLevels] = useState<Record<string, boolean>>({});
  const { error, busy, run } = useAction();
  useEffect(() => {
    void run(async () => setLevels(await apiGet("/api/v1/setup/activation")));
  }, [run]);
  return (
    <Card title="啟用賽程">
      <p>啟用後賽程會公開並可供比賽使用；重新產生後必須再次啟用。</p>
      {[
        ["practice", "練習"],
        ["qualification", "資格"],
        ["playoff", "季後賽"],
      ].map(([type, label]) => (
        <p key={type}>
          {label}：{levels[type] ? "已啟用" : "未啟用"}{" "}
          <button
            disabled={busy || levels[type]}
            onClick={() =>
              void run(async () => setLevels(await apiSend("POST", "/api/v1/setup/activation", { type })))
            }
          >
            啟用
          </button>
        </p>
      ))}
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}
interface Award {
  published: boolean;
  key: string;
  name: string;
  team: number;
  person: string;
}
export function Awards({ editable }: { editable: boolean }) {
  const [awards, setAwards] = useState<Award[]>([]);
  const { error, busy, run } = useAction();
  useEffect(() => {
    void run(async () => setAwards((await apiGet<{ awards: Award[] }>("/api/v1/awards")).awards));
  }, [run]);
  const update = (index: number, fields: Partial<Award>) =>
    setAwards(awards.map((award, position) => (index === position ? { ...award, ...fields } : award)));
  return (
    <Card title="獎項與頒獎">
      <p className="muted">得獎者在公布（揭曉或勾選已公布）之前不會出現在公開 API 和上傳的資料裡。</p>
      <datalist id="award-names">
        {["冠軍", "亞軍", "工程啟發獎", "團隊精神獎", "評審獎", "優秀志工獎"].map((name) => (
          <option key={name} value={name} />
        ))}
      </datalist>
      {awards.map((award, index) => (
        <fieldset key={award.key}>
          <legend>獎項 {index + 1}</legend>
          <label className="check">
            <input
              type="checkbox"
              disabled={!editable || busy}
              checked={award.published}
              onChange={(event) => update(index, { published: event.target.checked })}
            />
            已公布
          </label>
          <label>
            獎項名稱
            <input
              disabled={!editable}
              list="award-names"
              value={award.name}
              onChange={(event) => update(index, { name: event.target.value })}
            />
          </label>
          <label>
            隊號
            <input
              disabled={!editable}
              type="number"
              min="0"
              value={award.team || ""}
              onChange={(event) => update(index, { team: Number(event.target.value) })}
            />
          </label>
          <label>
            得獎人
            <input
              disabled={!editable}
              value={award.person}
              onChange={(event) => update(index, { person: event.target.value })}
            />
          </label>
          {editable && (
            <button
              disabled={busy}
              onClick={() => setAwards(awards.filter((_, position) => position !== index))}
            >
              移除
            </button>
          )}
          {[false, true].map((revealed) => (
            <button
              key={String(revealed)}
              disabled={busy}
              onClick={() =>
                void run(async () => {
                  if (editable) await apiSend("PUT", "/api/v1/awards", { awards });
                  await apiSend("PUT", "/api/v1/presentation", {
                    audience: "awards",
                    award: { key: award.key, revealed },
                  });
                  if (revealed) update(index, { published: true });
                })
              }
            >
              {revealed ? "揭曉得獎者" : "顯示獎項"}
            </button>
          ))}
        </fieldset>
      ))}
      {editable && (
        <>
          <button
            onClick={() =>
              setAwards([
                ...awards,
                { key: crypto.randomUUID(), name: "", team: 0, person: "", published: false },
              ])
            }
          >
            新增獎項
          </button>
          <button
            disabled={busy}
            onClick={() => void run(() => apiSend("PUT", "/api/v1/awards", { awards }))}
          >
            儲存獎項
          </button>
        </>
      )}
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}
export function RemoveTeam() {
  const [number, setNumber] = useState("");
  const { error, busy, run } = useAction();
  return (
    <Card title="移除隊伍">
      <label>
        隊號
        <input type="number" min="1" value={number} onChange={(event) => setNumber(event.target.value)} />
      </label>
      <button
        disabled={busy || !number}
        onClick={() =>
          void run(async () => {
            await apiSend("DELETE", `/api/v1/teams/${number}`);
            location.reload();
          })
        }
      >
        移除隊伍
      </button>
      <ErrorText>{error}</ErrorText>
      <p>有賽程後無法移除隊伍。</p>
    </Card>
  );
}

export function TeamCsvImport() {
  const action = useAction();
  const [message, setMessage] = useState("");
  return (
    <Card title="匯入隊伍 CSV">
      <p>標頭：number,name，可選填 wpaKey。</p>
      <input
        type="file"
        accept=".csv,text/csv"
        disabled={action.busy}
        onChange={(event) => {
          const file = event.target.files?.[0];
          if (!file) return;
          setMessage("");
          void action.run(async () => {
            const rows = parseTeamCsv(await file.text());
            const header = rows.shift()?.map((value) => value.trim()) ?? [];
            const numberIndex = header.indexOf("number");
            const nameIndex = header.indexOf("name");
            const keyIndex = header.indexOf("wpaKey");
            if (numberIndex < 0 || nameIndex < 0) throw new ApiError(422, "CSV 需要 number 與 name 標頭");
            const seen = new Set<number>();
            const teams = rows
              .filter((row) => row.some((value) => value.trim()))
              .map((row, index) => {
                const number = Number(row[numberIndex]);
                const name = row[nameIndex]?.trim();
                const wpaKey = keyIndex >= 0 ? row[keyIndex] : undefined;
                if (!Number.isInteger(number) || number < 1 || number > 25599 || !name || seen.has(number))
                  throw new ApiError(422, `第 ${index + 2} 行：隊號或隊名無效，或隊號重複`);
                if (wpaKey && !/^[\x20-\x7e]{8,63}$/.test(wpaKey))
                  throw new ApiError(422, `第 ${index + 2} 行：WPA 金鑰必須為 8–63 個可列印 ASCII 字元`);
                seen.add(number);
                return { number, name, ...(wpaKey ? { wpaKey } : {}) };
              });
            await apiSend("POST", "/api/v1/teams", { teams });
            setMessage(`已匯入 ${teams.length} 隊；重新開啟隊伍步驟可更新清單。`);
          });
        }}
      />
      <ErrorText>{action.error}</ErrorText>
      <p role="status">{message}</p>
    </Card>
  );
}
function parseTeamCsv(text: string): string[][] {
  const rows: string[][] = [];
  let row: string[] = [];
  let value = "";
  let quoted = false;
  const source = text.replace(/^\uFEFF/, "");
  for (let index = 0; index < source.length; index++) {
    const character = source[index];
    if (character === '"') {
      if (quoted && source[index + 1] === '"') {
        value += '"';
        index++;
      } else quoted = !quoted;
    } else if (!quoted && (character === "," || character === "\n" || character === "\r")) {
      row.push(value);
      value = "";
      if (character !== ",") {
        rows.push(row);
        row = [];
        if (character === "\r" && source[index + 1] === "\n") index++;
      }
    } else value += character;
  }
  if (quoted) throw new ApiError(422, "CSV 引號未閉合");
  row.push(value);
  rows.push(row);
  return rows;
}
