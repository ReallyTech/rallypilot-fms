/** The most alliances there can be, so no event suggests more than this. */
const maxAlliances = 8;
const minAlliances = 2;

/** How many alliances the teams can fill, picking every alliance in full. */
export function suggestedAlliances(teamCount: number, teamsPerAlliance: number): number {
  const fit = Math.floor(teamCount / Math.max(teamsPerAlliance, 1));
  return Math.min(maxAlliances, Math.max(minAlliances, fit));
}

/** Why this many alliances cannot all be filled, or "" when they can. */
export function allianceCountProblem(numAlliances: number, teamCount: number, teamsPerAlliance: number): string {
  if (teamCount === 0 || numAlliances * teamsPerAlliance <= teamCount) return "";
  return `${teamCount} 隊只夠組 ${suggestedAlliances(teamCount, teamsPerAlliance)} 個聯盟`;
}
