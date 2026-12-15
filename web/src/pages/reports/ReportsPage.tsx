import type { PageProps } from "../../routes";
import { Card, can } from "../../ui";
import "./reports.css";

interface ReportEntry {
  name: string;
  label: string;
  description: string;
  /** False for reports that are CSV only, with no print view. */
  printable?: boolean;
}

interface ReportGroup {
  title: string;
  /** Staff groups are hidden from referees, who may not open them. */
  staffOnly?: boolean;
  entries: ReportEntry[];
}

const groups: ReportGroup[] = [
  {
    title: "隊伍與賽程",
    entries: [
      { name: "teams", label: "隊伍名單", description: "隊伍名稱、地點與創隊年份" },
      { name: "schedule-practice", label: "練習賽賽程", description: "已啟用的練習賽" },
      { name: "schedule-qualification", label: "資格賽賽程", description: "已啟用的資格賽與每隊場次" },
      { name: "schedule-playoff", label: "聯盟賽賽程", description: "可見的聯盟賽場次" },
    ],
  },
  {
    title: "成績與排名",
    entries: [
      { name: "rankings", label: "隊伍排名", description: "依已公布成績計算的排名" },
      { name: "results", label: "比賽成績", description: "已公布的資格賽與聯盟賽成績" },
      { name: "fouls-cards", label: "犯規與卡片", description: "已公布場次的每筆犯規與紅黃牌，含記錄者與時間" },
    ],
  },
  {
    title: "聯盟賽",
    entries: [
      { name: "alliances", label: "聯盟賽聯盟名單", description: "聯盟成員與晉級狀態" },
      { name: "backups", label: "替補隊伍", description: "未被選入聯盟的隊伍，依排名排列" },
      { name: "bracket", label: "聯盟賽對戰表", description: "對戰順序、勝場與勝方" },
    ],
  },
  {
    title: "工作人員",
    staffOnly: true,
    entries: [
      { name: "cycle-qualification", label: "資格賽週期時間", description: "開賽、提交與公布時間" },
      { name: "cycle-playoff", label: "聯盟賽週期時間", description: "開賽、提交與公布時間" },
      { name: "awards", label: "獎項", description: "含尚未公布的得獎者" },
      { name: "score-edits", label: "成績修正紀錄", description: "修正時間、人員與說明", printable: false },
    ],
  },
];

export function ReportsPage({ user }: PageProps) {
  const staff = can(user, "fta", "scorekeeper");
  return (
    <div className="reports-page">
      <p className="muted report-hint">列印版會在新分頁開啟，可直接列印或在列印視窗中另存為 PDF。CSV 可用 Excel 開啟。</p>
      {groups
        .filter((group) => staff || !group.staffOnly)
        .map((group) => (
          <Card key={group.title} title={group.title}>
            <ul className="report-list">
              {group.entries.map((entry) => (
                <ReportRow key={entry.name} entry={entry} />
              ))}
              {group.staffOnly && can(user, "fta") && (
                <ReportRow
                  entry={{
                    name: "wpa-keys",
                    label: "WPA 金鑰",
                    description: "無線電設定站匯入用的 CSV，請妥善保管",
                    printable: false,
                  }}
                />
              )}
            </ul>
          </Card>
        ))}
      {can(user, "admin") && (
        <Card title="備份">
          <p>下載完整的資料庫副本，可用來還原整場活動。副本含密碼雜湊與 WPA 金鑰，必須妥善保管。</p>
          <div className="report-actions">
            <a className="button-link" href="/api/v1/backup" download>
              下載資料庫備份
            </a>
          </div>
        </Card>
      )}
    </div>
  );
}

function ReportRow({ entry }: { entry: ReportEntry }) {
  return (
    <li>
      <strong>{entry.label}</strong>
      <span className="muted">{entry.description}</span>
      <span className="report-actions">
        {entry.printable !== false && (
          <a className="button-link" href={`/print/${entry.name}`} target="_blank" rel="noopener noreferrer">
            列印
          </a>
        )}
        <a className="button-link secondary" href={`/api/v1/reports/${entry.name}.csv`} download>
          CSV
        </a>
      </span>
    </li>
  );
}
