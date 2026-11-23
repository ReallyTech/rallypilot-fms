import { useEffect, useState, type ReactNode } from "react";

const stageWidth = 1920;
const stageHeight = 1080;

/** Solid green, so a video mixer can key out everything else. */
const keyedBackground = "#00ff00";

/**
 * Accepts only a hex color, or "transparent" for a browser source laid over video,
 * since this value arrives in the URL.
 */
export function backgroundFrom(params: URLSearchParams, fallback = keyedBackground): string {
  const value = params.get("background") ?? "";
  if (value === "transparent") return value;
  return /^[0-9a-fA-F]{6}$/.test(value) ? `#${value}` : fallback;
}

function fitToWindow() {
  const scale = Math.min(window.innerWidth / stageWidth, window.innerHeight / stageHeight);
  return {
    scale,
    left: (window.innerWidth - stageWidth * scale) / 2,
    top: (window.innerHeight - stageHeight * scale) / 2,
  };
}

/**
 * A fixed 1920x1080 canvas scaled and centered in the window, so a display looks the
 * same at any resolution. Everything on top must be opaque: keying leaves fringes
 * around semi-transparent edges.
 */
export function Stage({ background, children }: { background: string; children: ReactNode }) {
  const [fit, setFit] = useState(fitToWindow);

  useEffect(() => {
    const refit = () => setFit(fitToWindow());
    window.addEventListener("resize", refit);
    return () => window.removeEventListener("resize", refit);
  }, []);

  // The console's page color would show through a transparent stage.
  useEffect(() => {
    if (background !== "transparent") return;
    const previous = document.body.style.background;
    document.body.style.background = "transparent";
    return () => {
      document.body.style.background = previous;
    };
  }, [background]);

  return (
    <div className="stage-frame" style={{ background }}>
      <div
        className="stage"
        style={{
          width: stageWidth,
          height: stageHeight,
          transform: `translate(${fit.left}px, ${fit.top}px) scale(${fit.scale})`,
        }}
      >
        {children}
      </div>
    </div>
  );
}
