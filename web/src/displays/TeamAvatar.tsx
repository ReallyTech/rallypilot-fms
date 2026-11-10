import { useState } from "react";
export function TeamAvatar({ team }: { team: number }) {
  return team > 0 ? <AvatarSources key={team} team={team} /> : null;
}
function AvatarSources({ team }: { team: number }) {
  const [sourceIndex, setSourceIndex] = useState(0);
  const sources = [
    "/static/teams/" + team + ".png",
    "/api/v1/teams/" + team + "/avatar",
    "/avatars/" + (team % 6) + ".svg",
  ];
  return (
    <img
      className="team-avatar"
      src={sources[sourceIndex]}
      style={sourceIndex === 1 ? { imageRendering: "pixelated" } : undefined}
      onError={() => setSourceIndex((current) => Math.min(current + 1, sources.length - 1))}
      alt=""
    />
  );
}
