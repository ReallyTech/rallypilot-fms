import { useEffect, useState } from "react";
import { getWpaKeys, putWpaKey, regenerateWpaKeys, type WpaKey } from "../../api";
import { askConfirm, ErrorText, useAction } from "../../ui";
import "./devices.css";

/** Matches the WPA2 passphrase rule: 8 to 63 printable ASCII characters. */
const wpaPassphrasePattern = /^[\x20-\x7e]{8,63}$/;

/** New keys are 10 characters; anything longer predates the short format. */
const shortKeyMaximum = 10;

export function WpaKeysPage() {
  const [keys, setKeys] = useState<WpaKey[]>([]);
  const action = useAction();
  const regenerate = useAction();
  useEffect(() => {
    void action.run(async () => setKeys((await getWpaKeys()).keys));
  }, [action.run]);
  const update = (key: WpaKey) =>
    setKeys((current) => current.map((entry) => (entry.number === key.number ? key : entry)));
  const longKeys = keys.filter((entry) => entry.wpaKey.length > shortKeyMaximum).length;
  return (
    <div className="wpa-keys-page split-layout">
      <section className="card split-main">
        <header>
          <h2>WPA 金鑰（{keys.length} 隊）</h2>
        </header>
        <ErrorText>{action.error}</ErrorText>
        {keys.length === 0 ? (
          <p className="muted">尚無隊伍</p>
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>隊伍</th>
                  <th>WPA 金鑰</th>
                  <th className="no-print">操作</th>
                </tr>
              </thead>
              <tbody>
                {keys.map((entry) => (
                  <KeyRow key={entry.number} entry={entry} update={update} />
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
      <div className="split-side no-print">
        <section className="card">
          <h2>匯出</h2>
          <p className="muted">
            每隊一組金鑰，讓機器人無線電連上場地基地台。新增隊伍時自動產生 10 碼大寫英數字，不含 0/O、1/I、B/8、S/5
            這類容易抄錯的字元。
          </p>
          <div className="actions">
            <a className="button-link" href="/api/v1/reports/wpa-keys.csv" download>
              下載 CSV
            </a>
            <button className="secondary" onClick={() => window.print()}>
              列印
            </button>
          </div>
        </section>
        <section className="card">
          <h2>重新產生</h2>
          {longKeys > 0 && (
            <p className="warning">有 {longKeys} 隊還是舊的長金鑰，重新產生後會改成 10 碼。</p>
          )}
          <p className="muted">已經設定好的機器人無線電都要重新設定，請在隊伍設定無線電之前做。</p>
          <button
            className="danger"
            disabled={regenerate.busy || keys.length === 0}
            onClick={async () => {
              if (await askConfirm("所有隊伍的 WPA 金鑰都會換新，已設定的無線電必須重設。確定？")) {
                void regenerate.run(async () => setKeys((await regenerateWpaKeys()).keys));
              }
            }}
          >
            全部重新產生
          </button>
          <ErrorText>{regenerate.error}</ErrorText>
        </section>
      </div>
    </div>
  );
}

function KeyRow({ entry, update }: { entry: WpaKey; update: (key: WpaKey) => void }) {
  const [editing, setEditing] = useState(false);
  const [value, setValue] = useState("");
  const [validation, setValidation] = useState("");
  const action = useAction();
  return (
    <tr>
      <th>{entry.number}</th>
      <td>
        <code>{entry.wpaKey}</code>
      </td>
      <td className="no-print">
        <div className="wpa-actions">
          {editing ? (
            <form
              onSubmit={(event) => {
                event.preventDefault();
                if (!wpaPassphrasePattern.test(value)) {
                  setValidation("金鑰必須為 8–63 個可列印 ASCII 字元");
                  return;
                }
                setValidation("");
                void action.run(async () => {
                  update(await putWpaKey(entry.number, value));
                  setEditing(false);
                });
              }}
            >
              <input
                aria-label={`${entry.number} WPA 金鑰`}
                value={value}
                autoFocus
                onChange={(event) => setValue(event.target.value)}
              />
              <button className="small" disabled={action.busy}>
                儲存
              </button>
              <button
                type="button"
                className="secondary small"
                disabled={action.busy}
                onClick={() => setEditing(false)}
              >
                取消
              </button>
            </form>
          ) : (
            <>
              <button
                className="secondary small"
                disabled={action.busy}
                onClick={() => {
                  setValue(entry.wpaKey);
                  setValidation("");
                  setEditing(true);
                }}
              >
                修改
              </button>
              <button
                className="secondary small"
                disabled={action.busy}
                onClick={async () => {
                  if (await askConfirm(`確定重新產生 ${entry.number} 的 WPA 金鑰？該隊的無線電需要重新設定。`))
                    void action.run(async () => update(await putWpaKey(entry.number, "")));
                }}
              >
                重新產生
              </button>
            </>
          )}
        </div>
        <ErrorText>{validation || action.error}</ErrorText>
      </td>
    </tr>
  );
}
