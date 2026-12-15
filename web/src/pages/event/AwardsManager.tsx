import { useCallback, useEffect, useState } from "react";
import { apiGet, apiSend } from "../../api";
import { Link } from "../../router";
import { askConfirm, Card, ErrorText, useAction } from "../../ui";
import { targetNames, usePublishingStatus } from "../publishing/PublishStatusBadge";
import "./awards.css";

interface Award {
  key: string;
  name: string;
  team?: number;
  person?: string;
  kind: "judged" | "winner" | "finalist";
  published: boolean;
}

interface Team {
  number: number;
  name: string;
  nickname?: string;
}

const blankAward: Award = { key: "", name: "", team: 0, person: "", kind: "judged", published: false };

const suggestedNames = ["Engineering Inspiration", "Team Spirit", "Judges' Award", "Safety", "Volunteer of the Year"];

const kindLabels: Record<Award["kind"], string> = {
  judged: "",
  winner: "冠軍聯盟（自動）",
  finalist: "決賽聯盟（自動）",
};

/** How often the page checks whether an upload is turned on and how it went. */
const publishingPollMs = 10000;

/**
 * Awards are entered one at a time, like Cheesy Arena: saving an award adds its two
 * lower thirds, one introducing it and one naming who won. Nothing is uploaded
 * until the upload button, which only appears while an upload is turned on.
 */
export function AwardsManager({ editable, canUpload }: { editable: boolean; canUpload: boolean }) {
  const [awards, setAwards] = useState<Award[]>([]);
  const [teams, setTeams] = useState<Team[]>([]);
  const { error, run } = useAction();

  const refresh = useCallback(async () => {
    const [listed, known] = await Promise.all([
      apiGet<{ awards: Award[] }>("/api/v1/awards"),
      apiGet<{ teams: Team[] }>("/api/v1/teams"),
    ]);
    setAwards(listed.awards);
    setTeams(known.teams);
  }, []);
  useEffect(() => {
    void run(refresh);
  }, [run, refresh]);

  return (
    <div className="split-layout">
      <div className="split-main">
        <Card title="獎項">
          <datalist id="award-names">
            {suggestedNames.map((name) => (
              <option key={name} value={name} />
            ))}
          </datalist>
          <div className="award-list">
            {awards.map((award) => (
              <AwardForm key={award.key} award={award} teams={teams} editable={editable} onChanged={() => void run(refresh)} />
            ))}
            {editable && <AwardForm key={`new-${awards.length}`} award={blankAward} teams={teams} editable onChanged={() => void run(refresh)} />}
          </div>
          <ErrorText>{error}</ErrorText>
        </Card>
      </div>
      <div className="split-side">
        <Card title="說明">
          <p className="muted">
            儲存獎項時會自動在<Link href="/event/lower-thirds">字幕</Link>加入兩則：一則只有獎項名稱，用來宣布；一則加上得獎者。
          </p>
          <p className="muted">冠軍和決賽聯盟的獎項會在聯盟賽打完、成績公布後自動建立，每隊一筆。</p>
          <p className="muted">得獎者在上傳前不會出現在公開資料裡。</p>
        </Card>
        {canUpload && <AwardsUpload awards={awards} onUploaded={() => void run(refresh)} />}
      </div>
    </div>
  );
}

function AwardForm({
  award,
  teams,
  editable,
  onChanged,
}: {
  award: Award;
  teams: Team[];
  editable: boolean;
  onChanged: () => void;
}) {
  const [name, setName] = useState(award.name);
  const [team, setTeam] = useState(award.team ?? 0);
  const [person, setPerson] = useState(award.person ?? "");
  const { error, busy, run } = useAction();
  const isNew = award.key === "";
  const changed = name !== award.name || team !== (award.team ?? 0) || person !== (award.person ?? "");

  const save = () =>
    void run(async () => {
      await apiSend("POST", "/api/v1/awards", { key: award.key, name, team, person });
      onChanged();
    });
  const remove = async () => {
    if (!await askConfirm(`刪除「${award.name}」和它的字幕？`)) return;
    void run(async () => {
      await apiSend("DELETE", `/api/v1/awards/${encodeURIComponent(award.key)}`);
      onChanged();
    });
  };

  return (
    <fieldset className={isNew ? "award-row new" : "award-row"} disabled={!editable || busy}>
      <legend>
        {isNew ? "新增獎項" : award.name}
        {kindLabels[award.kind] && <span className="badge info">{kindLabels[award.kind]}</span>}
        {award.published && <span className="badge ok">已上傳</span>}
      </legend>
      <label>
        獎項名稱
        <input list="award-names" value={name} placeholder="Safety" onChange={(event) => setName(event.target.value)} />
      </label>
      <label>
        得獎隊伍
        <select value={team} onChange={(event) => setTeam(Number(event.target.value))}>
          <option value={0}>無隊伍</option>
          {teams.map((candidate) => (
            <option key={candidate.number} value={candidate.number}>
              {candidate.number} {candidate.nickname || candidate.name}
            </option>
          ))}
        </select>
      </label>
      <label>
        得獎人
        <input value={person} onChange={(event) => setPerson(event.target.value)} />
      </label>
      {editable && (
        <div className="actions">
          <button disabled={!name.trim() || (!isNew && !changed)} onClick={save}>
            {isNew ? "新增" : "儲存"}
          </button>
          {!isNew && (
            <button className="danger" onClick={remove}>
              刪除
            </button>
          )}
        </div>
      )}
      <ErrorText>{error}</ErrorText>
    </fieldset>
  );
}

/** Sends every award at once, after the whole event is over. */
function AwardsUpload({ awards, onUploaded }: { awards: Award[]; onUploaded: () => void }) {
  const { targets } = usePublishingStatus(publishingPollMs);
  const { error, busy, run } = useAction();
  const [done, setDone] = useState("");
  const enabled = targets.filter((target) => target.enabled);
  if (enabled.length === 0) return null;

  const names = enabled.map((target) => targetNames[target.name]).join("、");
  const upload = async () => {
    if (!await askConfirm(`把全部 ${awards.length} 個獎項上傳到 ${names}？`)) return;
    void run(async () => {
      await apiSend("POST", "/api/v1/awards/upload");
      setDone(`已排入上傳：${awards.length} 個獎項`);
      onUploaded();
    });
  };

  return (
    <Card title="上傳獎項">
      <p className="muted">整場賽事結束、頒獎完畢後再上傳。上傳後若有更正，可以再按一次。</p>
      <p>上傳到：{names}</p>
      <div className="actions">
        <button disabled={busy || awards.length === 0} onClick={upload}>
          上傳獎項
        </button>
      </div>
      {done && <p className="muted">{done}</p>}
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}
