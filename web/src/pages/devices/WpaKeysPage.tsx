import { useEffect, useState } from "react";
import { getWpaKeys, putWpaKey, type WpaKey } from "../../api";
import { ErrorText, useAction } from "../../ui";
import "./devices.css";

/** Matches the WPA2 passphrase rule: 8 to 63 printable ASCII characters. */
const wpaPassphrasePattern = /^[\x20-\x7e]{8,63}$/;

export function WpaKeysPage() {
  const [keys, setKeys] = useState<WpaKey[]>([]);
  const action = useAction();
  useEffect(() => {
    void action.run(async () => setKeys((await getWpaKeys()).keys));
  }, [action.run]);
  const update = (key: WpaKey) =>
    setKeys((current) => current.map((entry) => (entry.number === key.number ? key : entry)));
  return (
    <div className="wpa-keys-page">
      <section className="card">
        <header>
          <h2>WPA 金鑰</h2>
          <button className="secondary no-print" onClick={() => window.print()}>
            列印
          </button>
        </header>
        <p className="muted no-print">
          每隊一組金鑰，用於機器人無線電連上場地基地台。新增隊伍時會自動產生；也可在匯入隊伍 CSV 時提供。
        </p>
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
                onClick={() => {
                  if (window.confirm(`確定重新產生 ${entry.number} 的 WPA 金鑰？該隊的無線電需要重新設定。`))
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
