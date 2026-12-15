import { useCallback, useEffect, useState } from "react";
import { ArrowDown, ArrowUp } from "lucide-react";
import { apiGet, apiSend } from "../../api";
import { useField } from "../../field";
import { Link } from "../../router";
import { askConfirm, Card, ErrorText, useAction } from "../../ui";
import "./awards.css";

interface LowerThird {
  id: number;
  topText: string;
  bottomText: string;
  awardKey?: string;
}

const blankCaption: LowerThird = { id: 0, topText: "", bottomText: "" };

/**
 * Saved captions for the broadcast, in the order they are used, like Cheesy Arena's
 * lower thirds page. Awards add their own; others are typed here. Showing one puts
 * it over the audience display and the lower-third display.
 */
export function LowerThirdsManager() {
  const [captions, setCaptions] = useState<LowerThird[]>([]);
  const { presentation } = useField();
  const { error, busy, run } = useAction();

  const refresh = useCallback(async () => {
    setCaptions((await apiGet<{ lowerThirds: LowerThird[] }>("/api/v1/lower-thirds")).lowerThirds);
  }, []);
  useEffect(() => {
    void run(refresh);
  }, [run, refresh]);

  const onAir = presentation?.lowerThird.visible ? presentation.lowerThird : undefined;
  const hide = () =>
    void run(() =>
      apiSend("PUT", "/api/v1/presentation", {
        lowerThird: { visible: false, title: onAir?.title ?? "", subtitle: onAir?.subtitle ?? "" },
      }),
    );

  return (
    <div className="split-layout">
      <div className="split-main">
        <Card title="字幕">
          <ul className="lower-third-list">
            {captions.map((caption, index) => (
              <CaptionRow
                key={caption.id}
                caption={caption}
                first={index === 0}
                last={index === captions.length - 1}
                onAir={onAir?.title === caption.topText && onAir?.subtitle === caption.bottomText}
                onChanged={() => void run(refresh)}
              />
            ))}
            <CaptionRow key={`new-${captions.length}`} caption={blankCaption} first last onAir={false} onChanged={() => void run(refresh)} />
          </ul>
          <ErrorText>{error}</ErrorText>
        </Card>
      </div>
      <div className="split-side">
        <Card title="播出中">
          {onAir ? (
            <>
              <p>
                <strong>{onAir.title}</strong>
                {onAir.subtitle && <br />}
                {onAir.subtitle}
              </p>
              <div className="actions">
                <button className="secondary" disabled={busy} onClick={hide}>
                  隱藏字幕
                </button>
              </div>
            </>
          ) : (
            <p className="muted">目前沒有字幕。</p>
          )}
          <p className="muted">
            字幕會疊在觀眾螢幕和「字幕」顯示器上。獎項的字幕由<Link href="/event/awards">獎項</Link>頁儲存時產生，改獎項會一併更新。
          </p>
        </Card>
      </div>
    </div>
  );
}

function CaptionRow({
  caption,
  first,
  last,
  onAir,
  onChanged,
}: {
  caption: LowerThird;
  first: boolean;
  last: boolean;
  onAir: boolean;
  onChanged: () => void;
}) {
  const [topText, setTopText] = useState(caption.topText);
  const [bottomText, setBottomText] = useState(caption.bottomText);
  const { error, busy, run } = useAction();
  const isNew = caption.id === 0;
  const changed = topText !== caption.topText || bottomText !== caption.bottomText;
  const empty = !topText.trim() && !bottomText.trim();

  const save = async () => {
    await apiSend("POST", "/api/v1/lower-thirds", { id: caption.id, topText, bottomText });
  };
  const act = (action: () => Promise<unknown>) =>
    void run(async () => {
      await action();
      onChanged();
    });
  // Showing an edited caption saves it first, so what is on air is what is listed.
  const show = () =>
    act(async () => {
      if (changed) await save();
      await apiSend("PUT", "/api/v1/presentation", {
        lowerThird: { visible: true, title: topText.trim(), subtitle: bottomText.trim() },
      });
    });

  return (
    <li className={onAir ? "lower-third-row on-air" : "lower-third-row"}>
      <input
        aria-label="上行文字"
        placeholder={isNew ? "新增字幕：上行" : "上行"}
        value={topText}
        disabled={busy}
        onChange={(event) => setTopText(event.target.value)}
      />
      <input
        aria-label="下行文字"
        placeholder="下行"
        value={bottomText}
        disabled={busy}
        onChange={(event) => setBottomText(event.target.value)}
      />
      <div className="actions">
        {isNew ? (
          <button className="small" disabled={busy || empty} onClick={() => act(save)}>
            新增
          </button>
        ) : (
          <>
            <button className="small" disabled={busy || empty} onClick={show}>
              {onAir ? "播出中" : "顯示"}
            </button>
            <button className="secondary small" disabled={busy || !changed || empty} onClick={() => act(save)}>
              儲存
            </button>
            <button
              className="secondary small icon"
              aria-label="上移"
              title="上移"
              disabled={busy || first}
              onClick={() => act(() => apiSend("POST", `/api/v1/lower-thirds/${caption.id}/move`, { up: true }))}
            >
              <ArrowUp size={16} />
            </button>
            <button
              className="secondary small icon"
              aria-label="下移"
              title="下移"
              disabled={busy || last}
              onClick={() => act(() => apiSend("POST", `/api/v1/lower-thirds/${caption.id}/move`, { up: false }))}
            >
              <ArrowDown size={16} />
            </button>
            <button
              className="danger small"
              disabled={busy}
              onClick={async () => {
                if (await askConfirm("刪除這則字幕？")) act(() => apiSend("DELETE", `/api/v1/lower-thirds/${caption.id}`));
              }}
            >
              刪除
            </button>
          </>
        )}
      </div>
      {caption.awardKey && <span className="award-tag">來自獎項</span>}
      <ErrorText>{error}</ErrorText>
    </li>
  );
}
