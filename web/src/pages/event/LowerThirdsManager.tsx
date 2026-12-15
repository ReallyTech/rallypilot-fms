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

/** One line of the list: a typed caption, or an award's announcement and reveal together. */
type Entry = { kind: "caption"; caption: LowerThird } | { kind: "award"; captions: LowerThird[] };

/** Groups each award's captions, which the awards page saves next to each other. */
function entriesOf(captions: LowerThird[]): Entry[] {
  const entries: Entry[] = [];
  for (const caption of captions) {
    const previous = entries.at(-1);
    if (caption.awardKey && previous?.kind === "award" && previous.captions[0].awardKey === caption.awardKey) {
      previous.captions.push(caption);
    } else if (caption.awardKey) {
      entries.push({ kind: "award", captions: [caption] });
    } else {
      entries.push({ kind: "caption", caption });
    }
  }
  return entries;
}

function entryCaptions(entry: Entry | undefined): LowerThird[] {
  if (!entry) return [];
  return entry.kind === "award" ? entry.captions : [entry.caption];
}

/**
 * Moves an entry past its neighbour. Captions move one place at a time, so each of
 * the entry's captions steps past every caption of the neighbour, keeping groups whole.
 */
async function moveEntry(entries: Entry[], index: number, up: boolean) {
  const own = entryCaptions(entries[index]);
  const steps = entryCaptions(entries[up ? index - 1 : index + 1]).length;
  for (const caption of up ? own : [...own].reverse()) {
    for (let step = 0; step < steps; step++) {
      await apiSend("POST", `/api/v1/lower-thirds/${caption.id}/move`, { up });
    }
  }
}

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
  const isOnAir = (caption: LowerThird) => onAir?.title === caption.topText && onAir?.subtitle === caption.bottomText;
  const entries = entriesOf(captions);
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
            {entries.map((entry, index) => {
              const shared = {
                first: index === 0,
                last: index === entries.length - 1,
                onMove: (up: boolean) => moveEntry(entries, index, up),
                onChanged: () => void run(refresh),
              };
              return entry.kind === "award" ? (
                <AwardCaptionRow key={entry.captions[0].id} captions={entry.captions} isOnAir={isOnAir} {...shared} />
              ) : (
                <CaptionRow key={entry.caption.id} caption={entry.caption} onAir={isOnAir(entry.caption)} {...shared} />
              );
            })}
            <CaptionRow
              key={`new-${captions.length}`}
              caption={blankCaption}
              first
              last
              onAir={false}
              onMove={async () => undefined}
              onChanged={() => void run(refresh)}
            />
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

interface RowProps {
  first: boolean;
  last: boolean;
  onMove: (up: boolean) => Promise<void>;
  onChanged: () => void;
}

/** Puts a caption on the audience display and the lower-third display. */
function showCaption(caption: { topText: string; bottomText: string }) {
  return apiSend("PUT", "/api/v1/presentation", {
    lowerThird: { visible: true, title: caption.topText.trim(), subtitle: caption.bottomText.trim() },
  });
}

/** Up and down for one line of the list. */
function MoveButtons({ first, last, busy, onMove }: { first: boolean; last: boolean; busy: boolean; onMove: (up: boolean) => void }) {
  return (
    <>
      <button className="secondary small icon" aria-label="上移" title="上移" disabled={busy || first} onClick={() => onMove(true)}>
        <ArrowUp size={16} />
      </button>
      <button className="secondary small icon" aria-label="下移" title="下移" disabled={busy || last} onClick={() => onMove(false)}>
        <ArrowDown size={16} />
      </button>
    </>
  );
}

/**
 * An award's captions as one line: announcing the award and revealing who won are
 * separate buttons, so the winner never goes up by mistake. The text comes from the
 * awards page, where it is changed.
 */
function AwardCaptionRow({
  captions,
  isOnAir,
  first,
  last,
  onMove,
  onChanged,
}: RowProps & { captions: LowerThird[]; isOnAir: (caption: LowerThird) => boolean }) {
  const { error, busy, run } = useAction();
  const intro = captions.find((caption) => !caption.bottomText);
  const reveal = captions.find((caption) => caption.bottomText);
  const act = (action: () => Promise<unknown>) =>
    void run(async () => {
      await action();
      onChanged();
    });
  const onAir = captions.some(isOnAir);
  return (
    <li className={onAir ? "lower-third-row award-captions on-air" : "lower-third-row award-captions"}>
      <div className="award-caption-text">
        <strong>{captions[0].topText}</strong>
        {reveal && <span className="muted">得獎：{reveal.bottomText}</span>}
      </div>
      <div className="actions">
        {intro && (
          <button className="small" disabled={busy} onClick={() => act(() => showCaption(intro))}>
            {isOnAir(intro) ? "宣布中" : "宣布獎項"}
          </button>
        )}
        {reveal && (
          <button className="small reveal" disabled={busy} onClick={() => act(() => showCaption(reveal))}>
            {isOnAir(reveal) ? "揭曉中" : "揭曉得獎隊伍"}
          </button>
        )}
        <MoveButtons first={first} last={last} busy={busy} onMove={(up) => act(() => onMove(up))} />
        <button
          className="danger small"
          disabled={busy}
          onClick={async () => {
            if (!(await askConfirm("刪除這個獎項的字幕？"))) return;
            act(async () => {
              for (const caption of captions) await apiSend("DELETE", `/api/v1/lower-thirds/${caption.id}`);
            });
          }}
        >
          刪除
        </button>
      </div>
      <span className="award-tag">來自獎項</span>
      <ErrorText>{error}</ErrorText>
    </li>
  );
}

function CaptionRow({
  caption,
  first,
  last,
  onAir,
  onMove,
  onChanged,
}: RowProps & { caption: LowerThird; onAir: boolean }) {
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
      await showCaption({ topText, bottomText });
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
            <MoveButtons first={first} last={last} busy={busy} onMove={(up) => act(() => onMove(up))} />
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
      <ErrorText>{error}</ErrorText>
    </li>
  );
}
