import { useEffect, useState, type ReactNode } from "react";

const stageWidth = 1920;
const stageHeight = 1080;

/** Solid green, so a video mixer can key out everything else. */
export const defaultBackground = "#00ff00";

/** Accepts only a hex color, since this value arrives in the URL. */
export function backgroundFrom(params: URLSearchParams): string {
  const value = params.get("background") ?? "";
  return /^[0-9a-fA-F]{3}([0-9a-fA-F]{3})?$/.test(value) ? `#${value}` : defaultBackground;
}

/**
 * A fixed 1920x1080 canvas scaled to fit the screen, so a display looks the same
 * at any resolution. Everything on top must be opaque: keying leaves fringes
 * around semi-transparent edges.
 */
export function Stage({ background, children }: { background: string; children: ReactNode }) {
  const [scale, setScale] = useState(1);

  useEffect(() => {
    const fit = () => setScale(Math.min(window.innerWidth / stageWidth, window.innerHeight / stageHeight));
    fit();
    window.addEventListener("resize", fit);
    return () => window.removeEventListener("resize", fit);
  }, []);

  return (
    <div className="stage-frame" style={{ background }}>
      <div className="stage" style={{ width: stageWidth, height: stageHeight, transform: `scale(${scale})` }}>
        {children}
      </div>
    </div>
  );
}
