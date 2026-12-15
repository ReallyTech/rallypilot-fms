import { useEffect, useState } from "react";
import { UnsavedMark, useUnsaved } from "../../unsaved";
import {
  getPublishingSettings,
  savePublishingSettings,
  testPublishing,
  resendPublishing,
  getPublishingPreview,
  importTbaTeams,
  type PublishingSettings,
  type PublishTarget,
  type TbaImportResult,
} from "../../api";
import type { PageProps } from "../../routes";
import { Card, ErrorText, can, formatTimestamp, useAction } from "../../ui";
import { targetNames, usePublishingStatus } from "./PublishStatusBadge";
import "./publishing.css";
import { translate } from "../../messages";

function formatUnixSeconds(seconds: number) {
  return formatTimestamp(seconds > 0 ? new Date(seconds * 1000).toISOString() : undefined);
}

export function PublishingPage({ user }: PageProps) {
  const admin = can(user, "admin");
  const { targets, error } = usePublishingStatus(2000);
  return (
    <div className="publishing-page split-layout">
      <div className="split-main">{admin && <PublishingSettingsForm />}</div>
      <div className="split-side">
        <Card title="狀態">
          <ErrorText>{error}</ErrorText>
          {targets.map((target) => (
            <TargetStatus key={target.name} target={target} />
          ))}
        </Card>
      </div>
    </div>
  );
}

function TargetStatus({ target }: { target: PublishTarget }) {
  const action = useAction();
  const [message, setMessage] = useState("");
  const failed = target.stopped || Boolean(target.lastError);
  const color = !target.enabled ? "disabled" : failed ? "bad" : target.pending ? "pending" : "good";
  const retrySeconds = Math.max(0, Math.ceil((target.nextAttemptAt ?? 0) - Date.now() / 1000));
  const state = !target.enabled
    ? "停用"
    : target.stopped
      ? "已停止重試"
      : target.lastError
        ? "上傳失敗，" + retrySeconds + " 秒後重試"
        : target.pending
          ? "等待上傳"
          : "已同步";
  return (
    <div className="publish-target">
      <div>
        <span className={"publish-dot " + color} />
        <strong>{targetNames[target.name]}</strong> · {state}
      </div>
      <div className="muted">最後成功：{formatUnixSeconds(target.lastSuccessAt)}</div>
      <ErrorText>{translate(target.lastError)}</ErrorText>
      {target.stopped && <p>修正設定後按「全部重新上傳」</p>}
      <div className="publish-actions">
        <button
          type="button"
          disabled={action.busy}
          onClick={() => {
            setMessage("");
            void action.run(() => resendPublishing(target.name));
          }}
        >
          全部重新上傳
        </button>
        <span className="publish-success" role="status">
          {message}
        </span>
      </div>
      <ErrorText>{action.error}</ErrorText>
    </div>
  );
}

export function SecretField({
  label,
  value,
  configured,
  onChange,
}: {
  label: string;
  value?: string | null;
  configured: boolean;
  onChange: (value: string | undefined) => void;
}) {
  const clearing = value === "";
  return (
    <label>
      {label}
      {/* Clear sits beside the box, so saving never moves it under the pointer. */}
      <span className="secret-row">
        <input
          type="password"
          autoComplete="new-password"
          value={value ?? ""}
          placeholder={clearing ? "儲存後清除" : configured ? "已設定（留空則不變）" : "尚未設定"}
          onChange={(event) => onChange(event.target.value || undefined)}
        />
        {configured && !value && (
          <>
            {clearing ? (
              <>
                <span className="muted">儲存後將清除</span>
                <button type="button" className="secondary small" onClick={() => onChange(undefined)}>
                  復原
                </button>
              </>
            ) : (
              <button type="button" className="secondary small" onClick={() => onChange("")}>
                清除
              </button>
            )}
          </>
        )}
      </span>
    </label>
  );
}

/** Tests a target with the form as it stands, before it is saved, and says whether it passed. */
function TestConnection({ target, settings }: { target: PublishTarget["name"]; settings: PublishingSettings }) {
  const test = useAction();
  const [passed, setPassed] = useState("");
  return (
    <div className="publish-actions">
      <button
        type="button"
        className="secondary"
        disabled={test.busy}
        onClick={() => {
          setPassed("");
          void test.run(async () => setPassed(translate((await testPublishing(target, settings)).message) || "通過"));
        }}
      >
        {test.busy ? "測試中…" : "測試連線"}
      </button>
      {passed && <span className="publish-success">通過・{passed}</span>}
      {test.error && <ErrorText>{"失敗：" + test.error}</ErrorText>}
    </div>
  );
}

function PublishingSettingsForm() {
  const [settings, setSettings] = useState<PublishingSettings | null>(null);
  const [savedSettings, setSavedSettings] = useState<PublishingSettings | null>(null);
  const dirty = useUnsaved(savedSettings, settings);
  const [savedReadKeySet, setSavedReadKeySet] = useState(false);
  const [loadError, setLoadError] = useState("");
  const [message, setMessage] = useState("");
  const action = useAction();
  useEffect(() => {
    let active = true;
    getPublishingSettings()
      .then((value) => {
        if (active) {
          setSettings(value);
          setSavedSettings(value);
          setSavedReadKeySet(value.tba.readKeySet);
        }
      })
      .catch((failure: unknown) => {
        if (active) setLoadError(failure instanceof Error ? failure.message : "無法載入上傳設定");
      });
    return () => {
      active = false;
    };
  }, []);
  if (!settings)
    return (
      <Card>
        <ErrorText>{loadError}</ErrorText>
        <p>載入上傳設定中</p>
      </Card>
    );
  const scoreboard = settings.scoreboard;
  const tba = settings.tba;
  function update(fields: Partial<PublishingSettings>) {
    setSettings((current) => (current ? { ...current, ...fields } : current));
    setMessage("");
  }
  return (
    <>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          setMessage("");
          void action.run(async () => {
            await savePublishingSettings(settings);
            const saved = {
              scoreboard: {
                ...scoreboard,
                secretSet: scoreboard.secret == null ? scoreboard.secretSet : Boolean(scoreboard.secret),
                secret: undefined,
              },
              tba: {
                ...tba,
                authSecretSet: tba.authSecret == null ? tba.authSecretSet : Boolean(tba.authSecret),
                readKeySet: tba.readKey == null ? tba.readKeySet : Boolean(tba.readKey),
                authSecret: undefined,
                readKey: undefined,
              },
            };
            setSettings(saved);
            setSavedSettings(saved);
            setSavedReadKeySet(saved.tba.readKeySet);
            setMessage("設定已儲存");
          });
        }}
      >
        <fieldset disabled={action.busy}>
          <Card title="Scoreboard">
            <label className="check">
              <input
                type="checkbox"
                role="switch"
                checked={scoreboard.enabled}
                onChange={(event) => update({ scoreboard: { ...scoreboard, enabled: event.target.checked } })}
              />
              啟用
            </label>
            <div className="publish-fields">
              {(
                [
                  ["baseUrl", "網址"],
                  ["eventKey", "活動代號"],
                  ["keyId", "金鑰 ID"],
                ] as const
              ).map(([key, label]) => (
                <label key={key}>
                  {label}
                  <input
                    value={scoreboard[key]}
                    onChange={(event) => update({ scoreboard: { ...scoreboard, [key]: event.target.value } })}
                  />
                </label>
              ))}
              <SecretField
                label="密鑰"
                value={scoreboard.secret}
                configured={scoreboard.secretSet}
                onChange={(secret) => update({ scoreboard: { ...scoreboard, secret } })}
              />
            </div>
            <TestConnection target="scoreboard" settings={settings} />
            <p className="muted">每次都送完整資料；賽程撤回或重新產生時，網站上的場次會同步刪除。</p>
          </Card>
          <Card title="The Blue Alliance">
            <label className="check">
              <input
                type="checkbox"
                role="switch"
                checked={tba.enabled}
                onChange={(event) => update({ tba: { ...tba, enabled: event.target.checked } })}
              />
              啟用上傳
            </label>
            <div className="publish-fields">
              <label>
                活動代碼
                <input
                  value={tba.eventCode}
                  placeholder="2026twtp"
                  onChange={(event) => update({ tba: { ...tba, eventCode: event.target.value } })}
                />
                <span className="muted">
                  {tba.eventCode.trim()
                    ? `上傳到 thebluealliance.com/event/${tba.eventCode.trim().toLowerCase()}`
                    : "填入活動代碼才知道要上傳到哪個活動"}
                </span>
              </label>
              <label>
                Auth ID
                <input
                  value={tba.authId}
                  onChange={(event) => update({ tba: { ...tba, authId: event.target.value } })}
                />
              </label>
              <SecretField
                label="Auth Secret"
                value={tba.authSecret}
                configured={tba.authSecretSet}
                onChange={(authSecret) => update({ tba: { ...tba, authSecret } })}
              />
              <SecretField
                label="Read API Key"
                value={tba.readKey}
                configured={tba.readKeySet}
                onChange={(readKey) => update({ tba: { ...tba, readKey } })}
              />
            </div>
            <TestConnection target="tba" settings={settings} />
            <p className="muted">
              上傳需要 TBA 發給這個活動的 Auth ID 與 Secret；Read API Key 用你自己的帳號在
              thebluealliance.com/account 申請，用來匯入隊伍資料。
            </p>
          </Card>
          <div className="publish-actions">
            <button disabled={action.busy}>儲存設定</button>
            <UnsavedMark dirty={dirty} />
            <span className="publish-success" role="status">
              {message}
            </span>
            <ErrorText>{action.error}</ErrorText>
          </div>
        </fieldset>
      </form>
      <ImportTeams readKeySet={savedReadKeySet} />
      <Preview />
    </>
  );
}

function ImportTeams({ readKeySet }: { readKeySet: boolean }) {
  const [overwrite, setOverwrite] = useState(false);
  const [results, setResults] = useState<TbaImportResult[] | null>(null);
  const action = useAction();
  return (
    <Card title="從 TBA 匯入隊伍資料">
      <p>從 TBA 填入隊伍名稱、所在地、創隊年份、機器人名稱與頭像。</p>
      <label className="check">
        <input
          type="checkbox"
          checked={overwrite}
          disabled={action.busy}
          onChange={(event) => setOverwrite(event.target.checked)}
        />
        覆寫已填寫的欄位
      </label>
      <div className="publish-actions">
        <button
          type="button"
          disabled={!readKeySet || action.busy}
          onClick={() => {
            setResults(null);
            void action.run(async () => setResults((await importTbaTeams({ overwrite })).teams));
          }}
        >
          {action.busy ? "匯入中" : "匯入全部隊伍"}
        </button>
        {!readKeySet && <span className="muted">請先填入並儲存 Read API Key</span>}
      </div>
      <ErrorText>{action.error}</ErrorText>
      {results && (
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>隊號</th>
                <th>結果</th>
                <th>頭像</th>
              </tr>
            </thead>
            <tbody>
              {results.map((result) => (
                <tr key={result.number}>
                  <td>{result.number}</td>
                  <td className={result.error ? "error" : undefined}>
                    {translate(result.error) || (result.updated ? "已更新" : "無變更")}
                  </td>
                  <td>{result.avatar ? "已下載" : ""}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {results.length === 0 && <p>沒有可匯入的隊伍</p>}
        </div>
      )}
    </Card>
  );
}

function Preview() {
  const [content, setContent] = useState("");
  const [opened, setOpened] = useState(false);
  const action = useAction();
  const load = () =>
    action.run(async () => setContent(JSON.stringify(await getPublishingPreview(), null, 2)));
  return (
    <Card>
      <details
        onToggle={(event) => {
          if (event.currentTarget.open && !opened) {
            setOpened(true);
            void load();
          }
        }}
      >
        <summary>上傳內容預覽</summary>
        <button type="button" disabled={action.busy} onClick={() => void load()}>
          重新載入
        </button>
        <ErrorText>{action.error}</ErrorText>
        <pre>{content}</pre>
      </details>
    </Card>
  );
}
