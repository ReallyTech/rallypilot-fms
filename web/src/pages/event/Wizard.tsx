import { type FormEvent, useEffect, useState } from "react";
import { UnsavedMark, useAnyUnsaved, useUnsaved } from "../../unsaved";
import { ApiError, apiGet, apiSend } from "../../api";
import type { PageProps } from "../../routes";
import { Link, usePathname } from "../../router";
import { Card, ErrorText, useAction, can } from "../../ui";
import { AwardsManager } from "./AwardsManager";
import { SettingsPage } from "./EventPages";
import { ReadinessCheck } from "./ReadinessCheck";
import { ScheduleBuilder } from "./ScheduleBuilder";
import { TeamsManager } from "./TeamsManager";
import { allianceCountProblem, suggestedAlliances } from "./allianceAdvice";
import { announceTeamsChanged, useTeamsRevision } from "./teamsRevision";
import "./wizard.css";
import { problemMessage } from "../../messages";

const steps = [
  ["settings", "設定"],
  ["teams", "隊伍"],
  ["practice", "練習賽程"],
  ["qualification", "資格賽程"],
  ["ready", "其他準備"],
  ["activate", "啟用"],
  ["playoffs", "聯盟賽"],
  ["awards", "獎項"],
];
export function Wizard({ user }: PageProps) {
  const pathname = usePathname();
  const lastSegment = pathname.split("/").pop() || "settings";
  // The wizard opens on its first step.
  const step = lastSegment === "wizard" ? "settings" : lastSegment;
  const teamsRevision = useTeamsRevision();
  const unsaved = useAnyUnsaved();
  const stepIndex = steps.findIndex(([key]) => key === step);
  const previous = steps[stepIndex - 1];
  const next = steps[stepIndex + 1];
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
  }, [pathname, teamsRevision]);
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
                {step === key && unsaved && <UnsavedMark dirty />}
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
            {step === "settings" && (
              <>
                <SettingsPage />
                <LogoForm />
              </>
            )}
            {step === "teams" && <TeamsManager />}
            {["practice", "qualification"].includes(step) && (
              <ScheduleBuilder key={step} matchType={step} teamCount={teamCount} allianceSize={allianceSize} />
            )}
            {step === "ready" && <ReadinessCheck />}
            {step === "activate" && <Activate />}
            {step === "playoffs" && (
              <>
                <PlayoffSetup teamCount={teamCount} allianceSize={allianceSize} />
                <p>
                  聯盟賽在資格賽結束後產生：在聯盟選擇頁選完聯盟並儲存，設定 M1 的開始時間後，賽圖和賽程會一起建立。
                  <Link href="/alliance/selection">前往聯盟選擇</Link>
                </p>
              </>
            )}
            {step === "awards" && (
              <AwardsManager editable={can(user, "admin", "scorekeeper")} canUpload={can(user, "admin", "scorekeeper")} />
            )}
          </>
        )}
        <div className="wizard-steps">
          {previous && <Link href={`/event/wizard/${previous[0]}`}>← 上一步：{previous[1]}</Link>}
          {unsaved && <UnsavedMark dirty />}
          {next && (
            <Link className="button-link" href={`/event/wizard/${next[0]}`}>
              下一步：{next[1]} →
            </Link>
          )}
        </div>
      </div>
    </div>
  );
}
interface PlayoffSettings {
  numAlliances: number;
  playoffFormat: string;
  [field: string]: unknown;
}

/** The alliance count and format, with a count the registered teams can fill offered up front. */
function PlayoffSetup({ teamCount, allianceSize }: { teamCount: number; allianceSize: number }) {
  const [settings, setSettings] = useState<PlayoffSettings | null>(null);
  const [saved, setSaved] = useState<PlayoffSettings | null>(null);
  const dirty = useUnsaved(saved, settings);
  const keep = (value: PlayoffSettings) => {
    setSettings(value);
    setSaved(value);
  };
  const [locked, setLocked] = useState(false);
  const [message, setMessage] = useState("");
  const { error, busy, run } = useAction();
  useEffect(() => {
    void run(async () => {
      const [loaded, selection, alliances] = await Promise.all([
        apiGet<PlayoffSettings>("/api/v1/event"),
        apiGet<{ active: boolean }>("/api/v1/alliance-selection"),
        apiGet<{ alliances: unknown[] }>("/api/v1/alliances"),
      ]);
      keep(loaded);
      setLocked(selection.active || alliances.alliances.length > 0);
    });
  }, [run]);
  if (!settings) return <ErrorText>{error}</ErrorText>;
  const suggested = suggestedAlliances(teamCount, allianceSize);
  const problem = allianceCountProblem(settings.numAlliances, teamCount, allianceSize);
  const change = (fields: Partial<PlayoffSettings>) => {
    setMessage("");
    setSettings({ ...settings, ...fields });
  };
  function save(event: FormEvent) {
    event.preventDefault();
    void run(async () => {
      keep(await apiSend<PlayoffSettings>("PUT", "/api/v1/event", settings));
      setMessage("已儲存");
    });
  }
  return (
    <Card title="聯盟數與賽制">
      <form className="playoff-setup" onSubmit={save}>
        <label>
          聯盟數
          <select
            value={settings.numAlliances}
            disabled={locked}
            aria-invalid={problem ? true : undefined}
            onChange={(event) => change({ numAlliances: Number(event.target.value) })}
          >
            {[2, 3, 4, 5, 6, 7, 8].map((count) => (
              <option key={count} value={count}>
                {count}
                {count === suggested ? "（建議）" : ""}
              </option>
            ))}
          </select>
        </label>
        {problem && <span className="warning">{problem}</span>}
        <label>
          賽制
          <select
            value={settings.playoffFormat}
            disabled={locked}
            onChange={(event) => change({ playoffFormat: event.target.value })}
          >
            <option value="double_elimination">雙敗淘汰</option>
            <option value="single_elimination">單敗淘汰</option>
          </select>
        </label>
        <button disabled={busy || locked}>儲存</button>
        <UnsavedMark dirty={dirty} />
        <span role="status" className="ok-text">
          {message}
        </span>
      </form>
      <p className="muted">
        {locked
          ? "聯盟選擇已開始，聯盟數和賽制已鎖定。"
          : `目前 ${teamCount} 隊、每聯盟 ${allianceSize} 隊，建議 ${suggested} 個聯盟。聯盟選擇開始後就不能再改。`}
      </p>
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}

async function rawSend(method: string, url: string, body?: BodyInit) {
  const response = await fetch(url, { method, body, credentials: "same-origin" });
  if (!response.ok) {
    const problem = await response.json();
    throw new ApiError(422, problemMessage(problem, "儲存失敗"));
  }
  return response;
}
export function LogoForm() {
  const [revision, setRevision] = useState(0);
  const [missing, setMissing] = useState<Record<string, boolean>>({});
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
        {["wide", "square"].filter((variant) => !missing[variant + revision]).map((variant) => (
          <img
            key={variant + revision}
            src={`/api/v1/event/logo/${variant}?revision=${revision}`}
            alt={`${variant} 標誌預覽`}
            onError={() => setMissing((current) => ({ ...current, [variant + revision]: true }))}
          />
        ))}
      </div>
      {missing["wide" + revision] && missing["square" + revision] && <p className="muted">目前沒有標誌。</p>}
      <button
        className="secondary"
        disabled={busy || (missing["wide" + revision] && missing["square" + revision])}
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
        ["practice", "練習賽"],
        ["qualification", "資格賽"],
        ["playoff", "聯盟賽"],
      ].map(([type, label]) => (
        <p key={type}>
          {label}：{levels[type] ? <span className="badge ok">已啟用</span> : "未啟用"}{" "}
          {!levels[type] && (
            <button
              disabled={busy}
              onClick={() =>
                void run(async () => setLevels(await apiSend("POST", "/api/v1/setup/activation", { type })))
              }
            >
              啟用{label}
            </button>
          )}
        </p>
      ))}
      <ErrorText>{error}</ErrorText>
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
            // A team already on the list keeps its other details; the CSV only sets its name.
            const existing = await apiGet<{ teams: { number: number }[] }>("/api/v1/teams");
            const known = new Map(existing.teams.map((team) => [team.number, team]));
            const merged = teams.map((team) => ({ ...known.get(team.number), ...team }));
            await apiSend("POST", "/api/v1/teams", { teams: merged });
            announceTeamsChanged();
            setMessage(`已匯入 ${teams.length} 隊。`);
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
