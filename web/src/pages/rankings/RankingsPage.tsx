import { useEffect, useState } from "react";
import { ApiError, apiGet } from "../../api";
import { useField } from "../../field";
import { Card, ErrorText } from "../../ui";
import "./rankings.css";
import { translate } from "../../messages";

interface Ranking {
  rank: number;
  team: number;
  played: number;
  rankingPoints: number;
  rankingScore: number;
  wins: number;
  losses: number;
  ties: number;
  disqualifications: number;
  /** Keyed by the season's ranking columns. */
  averages: Record<string, number>;
}

interface RankingColumn {
  key: string;
  label: string;
}

interface SeasonListing {
  info: { id: string; rankingColumns: RankingColumn[] };
}

const decimalPlaces = 2;

/**
 * The qualification standings with every criterion the season ranks by, in the order
 * it breaks ties: ranking score first, then each of the season's columns.
 */
export function RankingsPage() {
  const [rankings, setRankings] = useState<Ranking[]>([]);
  const [columns, setColumns] = useState<RankingColumn[]>([]);
  const [teamNames, setTeamNames] = useState<Map<number, string>>(new Map());
  const [error, setError] = useState("");
  // Standings change when a result posts, which ends the match's stage on the field.
  const stage = useField().match?.stage;

  useEffect(() => {
    Promise.all([
      apiGet<{ rankings: Ranking[] }>("/api/v1/rankings"),
      apiGet<{ seasonId: string }>("/api/v1/event"),
      apiGet<{ seasons: SeasonListing[] }>("/api/v1/seasons"),
      apiGet<{ teams: { number: number; name: string; nickname?: string }[] }>("/api/v1/teams"),
    ])
      .then(([standings, settings, catalog, teams]) => {
        setRankings(standings.rankings);
        setColumns(catalog.seasons.find((season) => season.info.id === settings.seasonId)?.info.rankingColumns ?? []);
        setTeamNames(new Map(teams.teams.map((team) => [team.number, team.nickname || team.name])));
        setError("");
      })
      .catch((failure: unknown) => setError(failure instanceof ApiError ? failure.message : "無法連線到伺服器"));
  }, [stage]);

  return (
    <Card>
      <ErrorText>{error}</ErrorText>
      {rankings.length === 0 ? (
        <p className="muted">尚無排名</p>
      ) : (
        <div className="table-wrap">
          <table className="rankings-table">
            <thead>
              <tr>
                <th>名次</th>
                <th>隊伍</th>
                <th className="number" title="排名分數：平均每場排名點數">
                  RS
                </th>
                {columns.map((column) => (
                  <th key={column.key} className="number">
                    {translate(column.label)}
                  </th>
                ))}
                <th className="number">RP</th>
                <th className="number">勝-負-平</th>
                <th className="number">DQ</th>
                <th className="number">場次</th>
              </tr>
            </thead>
            <tbody>
              {rankings.map((ranking) => (
                <tr key={ranking.team}>
                  <td className="rank">{ranking.rank}</td>
                  <td>
                    <strong>{ranking.team}</strong> <span className="muted">{teamNames.get(ranking.team)}</span>
                  </td>
                  <td className="number">{ranking.rankingScore.toFixed(decimalPlaces)}</td>
                  {columns.map((column) => (
                    <td key={column.key} className="number">
                      {(ranking.averages?.[column.key] ?? 0).toFixed(decimalPlaces)}
                    </td>
                  ))}
                  <td className="number">{ranking.rankingPoints}</td>
                  <td className="number">
                    {ranking.wins}-{ranking.losses}-{ranking.ties}
                  </td>
                  <td className="number">{ranking.disqualifications}</td>
                  <td className="number">{ranking.played}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {columns.length > 0 && (
        <p className="muted">
          排序依序比較：RS、{columns.map((column) => translate(column.label)).join("、")}，全部相同時以固定亂數決定。
        </p>
      )}
    </Card>
  );
}
