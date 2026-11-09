import { useEffect, useState } from "react";
export function TeamAvatar({ team }: { team: number }) {
  const [failed, setFailed] = useState(false);
  useEffect(() => setFailed(false), [team]);
  return team > 0 ? (
    <img
      className="team-avatar"
      src={failed ? `/avatars/${team % 6}.svg` : `/static/teams/${team}.png`}
      onError={() => setFailed(true)}
      alt=""
    />
  ) : null;
}
