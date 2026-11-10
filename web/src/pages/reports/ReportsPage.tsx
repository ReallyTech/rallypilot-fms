import type { PageProps } from "../../routes";
import { can } from "../../ui";

type Entry = [string, string, string];
const groups: [string, Entry[]][] = [
  [
    "隊伍與賽程",
    [
      ["teams", "隊伍名單", "隊伍名稱、地點與創隊年份"],
      ["schedule-practice", "練習賽賽程", "已啟用的練習賽"],
      ["schedule-qualification", "資格賽賽程", "已啟用的資格賽與每隊場次"],
      ["schedule-playoff", "季後賽賽程", "可見的季後賽場次"],
    ],
  ],
  [
    "成績與排名",
    [
      ["rankings", "隊伍排名", "已公布成績的排名統計"],
      ["results", "比賽成績", "已公布的資格賽與季後賽成績"],
    ],
  ],
  [
    "季後賽",
    [
      ["alliances", "季後賽聯盟", "聯盟成員與晉級狀態"],
      ["backups", "備援隊伍", "未被選入聯盟的排名隊伍"],
      ["bracket", "季後賽對戰表", "對戰順序、勝場與勝方"],
    ],
  ],
  [
    "工作人員",
    [
      ["cycle-qualification", "資格賽週期", "開賽、確認與公布時間"],
      ["cycle-playoff", "季後賽週期", "開賽、確認與公布時間"],
      ["awards", "獎項", "含尚未公布的獎項"],
      ["score-edits", "分數修改紀錄", "修改人員與備註"],
      ["wpa-keys", "無線網路金鑰", "供無線電設定站匯入，請妥善保管"],
    ],
  ],
];

export function ReportsPage({ user }: PageProps) {
  const staff = can(user, "admin", "fta", "scorekeeper");
  return (
    <section>
      <h2>報表</h2>
      {groups.map(([title, entries]) => {
        const visible = entries.filter(([name]) =>
          name === "wpa-keys" ? can(user, "admin", "fta") : title !== "工作人員" || staff,
        );
        return (
          visible.length > 0 && (
            <section className="card" key={title}>
              <h3>{title}</h3>
              <table>
                <tbody>
                  {visible.map(([name, label, description]) => (
                    <tr key={name}>
                      <th>{label}</th>
                      <td>{description}</td>
                      <td>
                        {name !== "wpa-keys" && name !== "score-edits" && (
                          <a href={`/print/${name}`} target="_blank" rel="noopener noreferrer">
                            列印
                          </a>
                        )}{" "}
                        <a href={`/api/v1/reports/${name}.csv`} download>
                          CSV
                        </a>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </section>
          )
        );
      })}
      {can(user, "admin") && (
        <section className="card">
          <h3>備份</h3>
          <p>完整副本包含密碼雜湊值與 WPA 金鑰，必須妥善保密。</p>
          <a href="/api/v1/backup" download>
            下載資料庫備份
          </a>
        </section>
      )}
    </section>
  );
}
