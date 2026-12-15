import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { UnsavedMark, useUnsaved } from "../../unsaved";
import { apiGet, apiSend } from "../../api";
import { fieldWarnings } from "../../shell/Shell";
import { useField } from "../../field";
import type { PageProps } from "../../routes";
import { Link, useQueryParam } from "../../router";
import { askConfirm, Card, ErrorText, can, useAction } from "../../ui";
import { phaseLabel } from "../../phaseLabels";
import { AccountsPage } from "../accounts/AccountsPage";
import { DevicesPage } from "../devices/DevicesPage";
import { WpaKeysPage } from "../devices/WpaKeysPage";
import { LogoForm } from "../event/Wizard";
import { usePublishingStatus } from "../publishing/PublishStatusBadge";
import { PublishingPage } from "../publishing/PublishingPage";
import { AutomationPanel, recordingHealth, useRecordingStatus } from "./AutomationPanel";
import { DatabasePanel } from "./DatabasePanel";
import { SystemPanel } from "./SystemPanel";
import "./settings.css";
import { translate } from "../../messages";
import { NexusPanel, nexusHealth, useNexusStatus } from "./NexusPanel";
import { allianceCountProblem } from "../event/allianceAdvice";

interface SeasonListing {
  info: { id: string; name: string };
  /** What a season option is when the event has not changed it. */
  defaultOptions: Record<string, number> | null;
  hasRuleModule: boolean;
  phases: { name: string; kind: string; defaultSeconds: number; required?: boolean }[];
}

interface EventSettings {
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
  numAlliances: number;
  playoffFormat: string;
  downloadTeamInfo: boolean;
}

type TabStatus = "ok" | "warn" | "bad" | null;

interface SettingsTab {
  id: string;
  label: string;
  /** Only administrators change event settings; the FTA looks after the field network. */
  adminOnly: boolean;
}

const settingsTabs: SettingsTab[] = [
  { id: "event", label: "活動", adminOnly: true },
  { id: "game", label: "比賽設定", adminOnly: true },
  { id: "network", label: "場地網路", adminOnly: false },
  { id: "upload", label: "上傳", adminOnly: true },
  { id: "automation", label: "自動化", adminOnly: true },
  { id: "wpa", label: "WPA 金鑰", adminOnly: false },
  { id: "accounts", label: "帳號", adminOnly: true },
  { id: "system", label: "系統", adminOnly: false },
];

/** RP thresholds each season lets an event change, as season option keys. */
const seasonThresholds: Record<string, { key: string; label: string }[]> = {
  frc2026: [
    { key: "energized", label: "能量充沛 RP 門檻" },
    { key: "supercharged", label: "超級充能 RP 門檻" },
    { key: "traversal", label: "攀登穿越 RP 門檻" },
  ],
};

const publishingPollMs = 5000;

/** The alliance counts the 聯盟賽 brackets support. */
const allianceCounts = [2, 3, 4, 5, 6, 7, 8];

/** Every setting a scorekeeper or FTA needs mid-event, one category per tab like Cheesy Arena. */
export function SettingsTabsPage({ user }: PageProps) {
  const admin = can(user, "admin");
  const tabs = settingsTabs.filter((tab) => admin || !tab.adminOnly);
  const [requested, setTab] = useQueryParam("tab", tabs[0]?.id ?? "network");
  const current = tabs.find((tab) => tab.id === requested) ?? tabs[0];
  const statuses = useTabStatuses(admin);

  return (
    <>
      <div className="settings-tabs-row">
        <nav className="tabs" aria-label="設定分類">
          {tabs.map((tab) => (
            <button
              key={tab.id}
              className={tab.id === current.id ? "tab current" : "tab"}
              aria-current={tab.id === current.id ? "page" : undefined}
              onClick={() => setTab(tab.id)}
            >
              {tab.label}
              {statuses[tab.id] && <i className={`status-dot ${statuses[tab.id]}`} aria-hidden />}
            </button>
          ))}
        </nav>
        {admin && (
          <Link href="/event/wizard" className="button-link secondary">
            用精靈一次設定
          </Link>
        )}
      </div>
      {(current.id === "event" || current.id === "game") && <EventSettingsTabs tab={current.id} />}
      {current.id === "network" && <DevicesPage />}
      {current.id === "upload" && <PublishingPage user={user} />}
      {current.id === "automation" && (
        <>
          <AutomationPanel />
          <NexusPanel />
        </>
      )}
      {current.id === "wpa" && <WpaKeysPage />}
      {current.id === "accounts" && <AccountsPage user={user} />}
      {current.id === "system" && <SystemPanel />}
    </>
  );
}

/** A dot beside a tab name, so a problem shows without opening the tab. */
function useTabStatuses(admin: boolean): Record<string, TabStatus> {
  const { snapshot, connected } = useField();
  const { targets } = usePublishingStatus(admin ? publishingPollMs : 0);
  const recording = useRecordingStatus(admin ? publishingPollMs : 0);
  const nexus = useNexusStatus(admin ? publishingPollMs : 0);
  const networkWarnings = fieldWarnings(snapshot, connected);
  const enabledTargets = targets.filter((target) => target.enabled);
  const uploadFailed = enabledTargets.some((target) => target.stopped || target.lastError);
  return {
    network: networkWarnings.length > 0 ? "warn" : snapshot ? "ok" : null,
    upload: !admin || enabledTargets.length === 0 ? null : uploadFailed ? "bad" : "ok",
    automation: worstHealth(recordingHealth(recording), nexusHealth(nexus)),
  };
}

/** The worse of two dots; null when neither has anything to say. */
function worstHealth(...dots: TabStatus[]): TabStatus {
  for (const level of ["bad", "warn", "ok"] as const) {
    if (dots.includes(level)) return level;
  }
  return null;
}

function EventSettingsTabs({ tab }: { tab: string }) {
  const [settings, setSettings] = useState<EventSettings | null>(null);
  const [saved, setSaved] = useState<EventSettings | null>(null);
  const dirty = useUnsaved(saved, settings);
  const keep = (value: EventSettings) => {
    setSettings(value);
    setSaved(value);
  };
  const [seasons, setSeasons] = useState<SeasonListing[]>([]);
  const [selectionStarted, setSelectionStarted] = useState(false);
  const [teamCount, setTeamCount] = useState(0);
  const [message, setMessage] = useState("");
  const { error, busy, run } = useAction();

  useEffect(() => {
    void run(async () => {
      const [loaded, catalog, selection, alliances, teams] = await Promise.all([
        apiGet<EventSettings>("/api/v1/event"),
        apiGet<{ seasons: SeasonListing[] }>("/api/v1/seasons"),
        apiGet<{ active: boolean }>("/api/v1/alliance-selection"),
        apiGet<{ alliances: unknown[] }>("/api/v1/alliances"),
        apiGet<{ teams: unknown[] }>("/api/v1/teams"),
      ]);
      setTeamCount(teams.teams.length);
      keep(loaded);
      setSeasons(catalog.seasons);
      // Alliance selection that has begun, or alliances already saved, lock the 聯盟賽 settings.
      setSelectionStarted(selection.active || alliances.alliances.length > 0);
    });
  }, [run]);

  if (!settings) {
    return (
      <Card>
        <ErrorText>{error}</ErrorText>
        {!error && "載入中"}
      </Card>
    );
  }
  const season = seasons.find((listing) => listing.info.id === settings.seasonId);
  const allianceProblem = allianceCountProblem(settings.numAlliances, teamCount, settings.teamsPerAlliance);
  const change = (fields: Partial<EventSettings>) => {
    setMessage("");
    setSettings({ ...settings, ...fields });
  };

  function save(event: FormEvent) {
    event.preventDefault();
    setMessage("");
    void run(async () => {
      keep(await apiSend<EventSettings>("PUT", "/api/v1/event", settings));
      setMessage("已儲存");
    });
  }

  async function selectSeason(id: string) {
    if (!await askConfirm("更換賽季會重設比賽時間和賽季門檻，確定要更換？")) return;
    setMessage("");
    void run(async () => {
      keep(await apiSend<EventSettings>("POST", "/api/v1/event/season", { id }));
      setMessage("已更換賽季，賽季相關設定已重設");
    });
  }

  const saveRow = (
    <div className="settings-save">
      <button disabled={busy}>儲存</button>
      <UnsavedMark dirty={dirty} />
      <span role="status" className="ok-text">
        {message}
      </span>
      <ErrorText>{error}</ErrorText>
    </div>
  );

  if (tab === "game") {
    const thresholds = seasonThresholds[settings.seasonId] ?? [];
    return (
      <form className="settings-grid" onSubmit={save}>
        <SettingsPanel title="比賽階段（秒）">
          <p className="muted">填 0 略過這個階段（標「必要」的不能略過）；下次載入比賽時生效。</p>
          {season?.phases.map((phase) => (
            <Field key={phase.name} label={phase.required ? `${phaseLabel(phase.name)}（必要）` : phaseLabel(phase.name)}>
              <input
                type="number"
                min={phase.required ? "1" : "0"}
                value={settings.phaseSeconds[phase.name] ?? phase.defaultSeconds}
                onChange={(event) =>
                  change({ phaseSeconds: { ...settings.phaseSeconds, [phase.name]: Number(event.target.value) } })
                }
              />
            </Field>
          ))}
        </SettingsPanel>
        <SettingsPanel title="RP 門檻與犯規">
          <p className="muted">有比賽成績後，計分相關設定會鎖定。</p>
          {thresholds.map(({ key, label }) => (
            <Field key={key} label={label}>
              <input
                type="number"
                min="0"
                value={settings.seasonOptions?.[key] ?? season?.defaultOptions?.[key] ?? 0}
                onChange={(event) =>
                  change({ seasonOptions: { ...settings.seasonOptions, [key]: Number(event.target.value) } })
                }
              />
            </Field>
          ))}
          <Field label="Minor 犯規分">
            <input
              type="number"
              min="0"
              value={settings.minorFoulPoints}
              onChange={(event) => change({ minorFoulPoints: Number(event.target.value) })}
            />
          </Field>
          <Field label="Major 犯規分">
            <input
              type="number"
              min="0"
              value={settings.majorFoulPoints}
              onChange={(event) => change({ majorFoulPoints: Number(event.target.value) })}
            />
          </Field>
          {season?.hasRuleModule && (
            <label className="check">
              <input
                type="checkbox"
                checked={settings.useRuleModule}
                onChange={(event) => change({ useRuleModule: event.target.checked })}
              />
              使用規則細項模組（記錄規則編號，G206 影響 RP）
            </label>
          )}
        </SettingsPanel>
        {saveRow}
      </form>
    );
  }

  return (
    <div className="split-layout">
      <form className="split-main" onSubmit={save}>
        <SettingsPanel title="活動">
          <Field label="活動名稱">
            <input value={settings.name} onChange={(event) => change({ name: event.target.value })} />
          </Field>
          <Field label="活動代碼">
            <input value={settings.eventKey} onChange={(event) => change({ eventKey: event.target.value })} />
          </Field>
          <Field label="賽季">
            <select value={settings.seasonId} disabled={busy} onChange={(event) => selectSeason(event.target.value)}>
              {seasons.map(({ info }) => (
                <option key={info.id} value={info.id}>
                  {translate(info.name)}
                </option>
              ))}
            </select>
          </Field>
          <Field label="每聯盟隊數">
            <select
              value={settings.teamsPerAlliance}
              onChange={(event) => change({ teamsPerAlliance: Number(event.target.value) })}
            >
              {[1, 2, 3].map((count) => (
                <option key={count} value={count}>
                  {count}
                </option>
              ))}
            </select>
          </Field>
          <label className="check">
            <input
              type="checkbox"
              checked={settings.useDriverStations}
              onChange={(event) => change({ useDriverStations: event.target.checked })}
            />
            使用 Driver Station（關閉後載入比賽即全部 Bypass，不設定網路）
          </label>
          <label className="check">
            <input
              type="checkbox"
              checked={settings.downloadTeamInfo}
              onChange={(event) => change({ downloadTeamInfo: event.target.checked })}
            />
            新增隊伍時從 The Blue Alliance 下載隊伍資料
          </label>
          <p className="muted">
            下載會用「上傳」分頁設定的 TBA Read API Key。賽季在有成績後鎖定，每聯盟隊數在有賽程後鎖定。
          </p>
        </SettingsPanel>
        <SettingsPanel title="聯盟賽">
          <Field label="聯盟數">
            <select
              value={settings.numAlliances}
              disabled={selectionStarted}
              aria-invalid={allianceProblem ? true : undefined}
              onChange={(event) => change({ numAlliances: Number(event.target.value) })}
            >
              {allianceCounts.map((count) => (
                <option key={count} value={count}>
                  {count}
                </option>
              ))}
            </select>
          </Field>
          {allianceProblem && <p className="warning">{allianceProblem}</p>}
          <Field label="賽制">
            <select
              value={settings.playoffFormat}
              disabled={selectionStarted}
              onChange={(event) => change({ playoffFormat: event.target.value })}
            >
              <option value="double_elimination">雙敗淘汰</option>
              <option value="single_elimination">單敗淘汰</option>
            </select>
          </Field>
          <Field label="替補上限">
            <input
              type="number"
              min="0"
              value={settings.backupLimit}
              onChange={(event) => change({ backupLimit: Number(event.target.value) })}
            />
          </Field>
          <p className="muted">
            {selectionStarted ? "聯盟選擇已開始，聯盟數和賽制已鎖定。" : "聯盟選擇開始後，聯盟數和賽制就不能再改。"}
          </p>
        </SettingsPanel>
        <SettingsPanel title="場地方向">
          <Field label="從計分桌看出去">
            <select
              value={settings.redOnLeft ? "red" : "blue"}
              onChange={(event) => change({ redOnLeft: event.target.value === "red" })}
            >
              <option value="blue">藍方在左、紅方在右</option>
              <option value="red">紅方在左、藍方在右</option>
            </select>
          </Field>
          <p className="muted">
            比賽控制和所有顯示器都照這個方向。單台螢幕擺放方向不同時，到
            <Link href="/displays">顯示器管理</Link>把那台設為翻轉。
          </p>
        </SettingsPanel>
        {saveRow}
      </form>
      <div className="split-side">
        <LogoForm />
        <DatabasePanel />
      </div>
    </div>
  );
}

function SettingsPanel({ title, children }: { title: string; children: ReactNode }) {
  return <Card title={title}>{children}</Card>;
}

/** A label beside its input, the way settings forms read down a column. */
function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="settings-field">
      <span>{label}</span>
      {children}
    </label>
  );
}
