import { useEffect, useState } from "react";
import { getWpaKeys, putWpaKey, type WpaKey } from "../../api";
import { ErrorText, useAction } from "../../ui";
import "./devices.css";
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
      <h2>WPA 金鑰</h2>
      <ErrorText>{action.error}</ErrorText>
      <button className="no-print" onClick={() => window.print()}>
        列印
      </button>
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
        {editing ? (
          <form
            onSubmit={(event) => {
              event.preventDefault();
              if (!/^[\x20-\x7e]{8,63}$/.test(value)) {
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
              onChange={(event) => setValue(event.target.value)}
            />
            <button disabled={action.busy}>儲存</button>
            <button type="button" disabled={action.busy} onClick={() => setEditing(false)}>
              取消
            </button>
          </form>
        ) : (
          <button
            disabled={action.busy}
            onClick={() => {
              setValue(entry.wpaKey);
              setValidation("");
              setEditing(true);
            }}
          >
            修改
          </button>
        )}
        <button
          disabled={action.busy}
          onClick={() => {
            if (window.confirm(`確定重新產生 ${entry.number} 的 WPA 金鑰？`))
              void action.run(async () => update(await putWpaKey(entry.number, "")));
          }}
        >
          重新產生
        </button>
        <ErrorText>{validation || action.error}</ErrorText>
      </td>
    </tr>
  );
}
