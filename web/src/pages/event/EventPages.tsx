import { useEffect, useState, type FormEvent } from "react";
import { apiGet, apiSend } from "../../api";
import { Card, ErrorText, useAction } from "../../ui";

interface SeasonListing {
  info: { id: string; name: string; rankingColumns: { key: string; label: string }[] };
  defaultOptions: Record<string, number> | null;
  hasRuleModule: boolean;
  phases: { name: string; kind: string; defaultSeconds: number }[];
}

interface Settings {
  eventKey: string;
  name: string;
  seasonId: string;
  seasonOptions: Record<string, number>;
  phaseSeconds: Record<string, number>;
  minorFoulPoints: number;
  majorFoulPoints: number;
  useRuleModule: boolean;
  teamsPerAlliance: number;
  useDriverStations: boolean;
  backupLimit: number;
  redOnLeft: boolean;
}

export function SettingsPage() {
  const [settings, setSettings] = useState<Settings | null>(null);
  const [seasons, setSeasons] = useState<SeasonListing[]>([]);
  const [message, setMessage] = useState("");
  const { error, busy, run } = useAction();

  useEffect(() => {
    apiGet<Settings>("/api/v1/event")
      .then(setSettings)
      .catch(() => undefined);
    apiGet<{ seasons: SeasonListing[] }>("/api/v1/seasons")
      .then((data) => setSeasons(data.seasons))
      .catch(() => undefined);
  }, []);

  if (!settings) {
    return <Card>載入中</Card>;
  }
  const season = seasons.find((listing) => listing.info.id === settings.seasonId);
  const change = (fields: Partial<Settings>) => setSettings({ ...settings, ...fields });

  function save(event: FormEvent) {
    event.preventDefault();
    setMessage("");
    void run(async () => {
      setSettings(await apiSend<Settings>("PUT", "/api/v1/event", settings));
      setMessage("已儲存");
    });
  }

  function selectSeason(id: string) {
    setMessage("");
    void run(async () => {
      setSettings(await apiSend<Settings>("POST", "/api/v1/event/season", { id }));
      setMessage("已更換賽季，賽季相關設定已重設");
    });
  }

  return (
    <Card title="活動設定">
      <form className="stack" onSubmit={save}>
        <label>
          活動名稱
          <input value={settings.name} onChange={(e) => change({ name: e.target.value })} />
        </label>
        <label>
          活動代碼
          <input value={settings.eventKey} onChange={(e) => change({ eventKey: e.target.value })} />
        </label>
        <label>
          賽季（有比賽成績後鎖定）
          <select value={settings.seasonId} disabled={busy} onChange={(e) => selectSeason(e.target.value)}>
            {seasons.map(({ info }) => (
              <option key={info.id} value={info.id}>
                {info.name}
              </option>
            ))}
          </select>
        </label>
        <label>
          每聯盟隊數（有賽程後鎖定）
          <select
            value={settings.teamsPerAlliance}
            onChange={(e) => change({ teamsPerAlliance: Number(e.target.value) })}
          >
            {[1, 2, 3].map((count) => (
              <option key={count} value={count}>
                {count}
              </option>
            ))}
          </select>
        </label>
        <label className="check">
          <input
            type="checkbox"
            checked={settings.useDriverStations}
            onChange={(e) => change({ useDriverStations: e.target.checked })}
          />
          使用 Driver Station（關閉後載入比賽即全部 Bypass，不設定網路）
        </label>
        <div className="load-form">
          <label>
            Minor 犯規分
            <input
              type="number"
              min="0"
              value={settings.minorFoulPoints}
              onChange={(e) => change({ minorFoulPoints: Number(e.target.value) })}
            />
          </label>
          <label>
            Major 犯規分
            <input
              type="number"
              min="0"
              value={settings.majorFoulPoints}
              onChange={(e) => change({ majorFoulPoints: Number(e.target.value) })}
            />
          </label>
          <label>
            替補上限
            <input
              type="number"
              min="0"
              value={settings.backupLimit}
              onChange={(e) => change({ backupLimit: Number(e.target.value) })}
            />
          </label>
        </div>
        <label>
          場地方向（從計分桌看出去）
          <select
            value={settings.redOnLeft ? "red" : "blue"}
            onChange={(e) => change({ redOnLeft: e.target.value === "red" })}
          >
            <option value="blue">藍方在左、紅方在右</option>
            <option value="red">紅方在左、藍方在右</option>
          </select>
        </label>
        {season?.hasRuleModule && (
          <label className="check">
            <input
              type="checkbox"
              checked={settings.useRuleModule}
              onChange={(e) => change({ useRuleModule: e.target.checked })}
            />
            使用規則細項模組（記錄規則編號，G206 影響 RP）
          </label>
        )}
        <fieldset>
          <legend>比賽時間（秒，0 表示略過；下次載入比賽時生效）</legend>
          <div className="load-form">
            {season?.phases.map((phase) => (
              <label key={phase.name}>
                {phase.name}
                <input
                  type="number"
                  min="0"
                  value={settings.phaseSeconds[phase.name] ?? phase.defaultSeconds}
                  onChange={(e) =>
                    change({
                      phaseSeconds: { ...settings.phaseSeconds, [phase.name]: Number(e.target.value) },
                    })
                  }
                />
              </label>
            ))}
          </div>
        </fieldset>
        {settings.seasonId === "frc2026" && (
          <fieldset>
            <legend>賽季門檻</legend>
            {[
              ["energized", "能量充沛"],
              ["supercharged", "超級充能"],
              ["traversal", "攀登穿越"],
            ].map(([key, label]) => (
              <label key={key}>
                {label}
                <input
                  type="number"
                  min="0"
                  value={settings.seasonOptions?.[key] ?? season?.defaultOptions?.[key] ?? 0}
                  onChange={(event) =>
                    change({ seasonOptions: { ...settings.seasonOptions, [key]: Number(event.target.value) } })
                  }
                />
              </label>
            ))}
          </fieldset>
        )}
        <button disabled={busy}>儲存</button>
      </form>
      {message && <p className="muted">{message}</p>}
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}

export function SchedulePage() {
  const [matchType, setMatchType] = useState("qualification");
  const [perTeam, setPerTeam] = useState("10");
  const [message, setMessage] = useState("");
  const { error, busy, run } = useAction();

  function generate(event: FormEvent) {
    event.preventDefault();
    setMessage("");
    void run(async () => {
      const result = await apiSend<{ matches: unknown[] }>("POST", "/api/v1/schedule/generate", {
        type: matchType,
        matchesPerTeam: Number(perTeam),
        seed: Date.now(),
      });
      setMessage(`已產生 ${result.matches.length} 場`);
    });
  }

  return (
    <Card title="賽程">
      <form className="load-form" onSubmit={generate}>
        <label>
          賽程類型
          <select value={matchType} onChange={(e) => setMatchType(e.target.value)}>
            <option value="practice">練習</option>
            <option value="qualification">資格</option>
          </select>
        </label>
        <label>
          每隊場次
          <input type="number" min="1" value={perTeam} onChange={(e) => setPerTeam(e.target.value)} />
        </label>
        <button className="secondary" disabled={busy}>
          產生賽程
        </button>
      </form>
      {message && <p className="muted">{message}</p>}
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}

export function PlayoffsPage() {
  const [text, setText] = useState("");
  const [format, setFormat] = useState("double_elimination");
  const [message, setMessage] = useState("");
  const { error, busy, run } = useAction();

  useEffect(() => {
    apiGet<{ alliances: { picks: number[] }[] }>("/api/v1/alliances")
      .then((result) => setText(result.alliances.map((alliance) => alliance.picks.join(" ")).join("\n")))
      .catch(() => undefined);
  }, []);
  function submit(event: FormEvent) {
    event.preventDefault();
    setMessage("");
    const alliances = text
      .split("\n")
      .map((line) =>
        line
          .split(/[,\s]+/)
          .map(Number)
          .filter(Boolean),
      )
      .filter((picks) => picks.length > 0)
      .map((picks, i) => ({ seed: i + 1, picks }));
    void run(async () => {
      await apiSend("PUT", "/api/v1/alliances", { alliances });
      await apiSend("POST", "/api/v1/playoffs/generate", { format });
      setMessage(`已產生 ${alliances.length} 聯盟賽圖`);
    });
  }

  return (
    <Card title="聯盟與季後賽">
      <form className="stack" onSubmit={submit}>
        <label>
          每行一個聯盟，依種子排序，隊長在最前面
          <textarea
            rows={4}
            value={text}
            placeholder={"254 1678 1114\n971 118 2056"}
            onChange={(e) => setText(e.target.value)}
          />
        </label>
        <label>
          賽制
          <select value={format} onChange={(e) => setFormat(e.target.value)}>
            <option value="double_elimination">雙敗</option>
            <option value="single_elimination">單敗</option>
          </select>
        </label>
        <button className="secondary" disabled={busy}>
          儲存並產生賽圖
        </button>
      </form>
      {message && <p className="muted">{message}</p>}
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}
