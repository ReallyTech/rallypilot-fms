import { useEffect, useState, type FormEvent } from "react";
import { apiGet, apiSend } from "../../api";
import { Card, ErrorText, useAction } from "../../ui";

/** When the audience display changes screen by itself. */
export interface AudienceRules {
  onMatchStart: boolean;
  onMatchEnd: boolean;
  onResultPost: boolean;
  onPlannedBreak: boolean;
  onMatchLoad: boolean;
  /** The preview a match load shows; the match page's preview button uses it too. */
  loadPreview: "preview" | "preview_half";
  afterBreak: "logo" | "logo_backdrop" | "preview" | "preview_half";
  scoreDwellSeconds: number;
  resultHoldSeconds: number;
}

const rulesPath = "/api/v1/displays/audience-rules";

const switches: { name: keyof AudienceRules; label: string }[] = [
  { name: "onMatchLoad", label: "載入比賽後切到賽前介紹" },
  { name: "onMatchStart", label: "開賽時切到比賽畫面" },
  { name: "onMatchEnd", label: "比賽結束後切成空白" },
  { name: "onResultPost", label: "公布成績時切到成績畫面" },
  { name: "onPlannedBreak", label: "預排休息開始時切到休息倒數" },
];

/** The page-level panel for the audience display's automatic switching, with its own save. */
export function AudienceRulesPanel() {
  const [saved, setSaved] = useState<AudienceRules | null>(null);
  const [draft, setDraft] = useState<AudienceRules | null>(null);
  const [justSaved, setJustSaved] = useState(false);
  const { error, busy, run } = useAction();

  useEffect(() => {
    apiGet<AudienceRules>(rulesPath)
      .then((rules) => {
        setSaved(rules);
        setDraft(rules);
      })
      .catch(() => undefined);
  }, []);

  if (!draft || !saved) return null;
  const dirty = JSON.stringify(draft) !== JSON.stringify(saved);
  const change = (next: Partial<AudienceRules>) => {
    setJustSaved(false);
    setDraft({ ...draft, ...next });
  };

  function save(event: FormEvent) {
    event.preventDefault();
    void run(async () => {
      const stored = await apiSend<AudienceRules>("PUT", rulesPath, draft);
      setSaved(stored);
      setDraft(stored);
      setJustSaved(true);
    });
  }

  return (
    <Card title="觀眾畫面自動切換">
      <form className={dirty ? "audience-rules dirty" : "audience-rules"} onSubmit={save}>
        <div className="audience-switches">
          {switches.map(({ name, label }) => (
            <label key={name} className="check">
              <input
                type="checkbox"
                checked={Boolean(draft[name])}
                onChange={(event) => change({ [name]: event.target.checked })}
              />
              {label}
            </label>
          ))}
        </div>
        <div className="audience-timing">
          <label>
            賽前介紹大小（載入比賽後與「顯示賽前介紹」按鈕）
            <select
              value={draft.loadPreview}
              onChange={(event) => change({ loadPreview: event.target.value as AudienceRules["loadPreview"] })}
            >
              <option value="preview">整頁</option>
              <option value="preview_half">半頁（只佔下半部）</option>
            </select>
          </label>
          <label>
            休息結束後顯示
            <select
              value={draft.afterBreak}
              onChange={(event) => change({ afterBreak: event.target.value as AudienceRules["afterBreak"] })}
            >
              <option value="preview">賽前介紹（整頁）</option>
              <option value="preview_half">賽前介紹（半頁）</option>
              <option value="logo">Logo</option>
              <option value="logo_backdrop">Logo（滿版）</option>
            </select>
          </label>
          <label>
            比賽結束後最終分數停留（秒）
            <input
              type="number"
              min={0}
              max={60}
              value={draft.scoreDwellSeconds}
              onChange={(event) => change({ scoreDwellSeconds: Number(event.target.value) })}
            />
          </label>
          <label>
            公布後成績停留（秒）
            <input
              type="number"
              min={0}
              max={600}
              value={draft.resultHoldSeconds}
              onChange={(event) => change({ resultHoldSeconds: Number(event.target.value) })}
            />
          </label>
        </div>
        <p className="muted">
          成績停留時間到了之後，才會換成休息倒數或下一場的賽前介紹；沒有這兩件事時，成績會一直顯示。期間手動切換畫面時，以手動選擇為準。
        </p>
        <ErrorText>{error}</ErrorText>
        <div className="actions">
          <button disabled={busy || !dirty}>儲存</button>
          {dirty && (
            <button type="button" className="secondary" onClick={() => setDraft(saved)}>
              還原
            </button>
          )}
          {justSaved && !dirty && <span className="badge ok">已儲存，下一次比賽事件起生效</span>}
        </div>
      </form>
    </Card>
  );
}
