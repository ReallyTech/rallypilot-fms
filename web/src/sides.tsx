import { useState } from "react";
import { useRedOnLeft } from "./displays/data";

export type AllianceSide = "red" | "blue";

const flippedStorageKey = "rallypilot.sidesFlipped";

function storedFlipped(): boolean {
  try {
    return localStorage.getItem(flippedStorageKey) === "1";
  } catch {
    return false;
  }
}

/**
 * The alliances left to right, as the event's field orientation puts them from the
 * scoring table. A referee tablet standing on the other side of the field can flip
 * it; the choice stays on that tablet only, like a display set to reversed. Pages at
 * the scoring table pass flippable false and always follow the event.
 */
export function useAllianceSides(flippable = true) {
  const redOnLeft = useRedOnLeft();
  const [flipped, setFlipped] = useState(storedFlipped);
  const sides: AllianceSide[] = redOnLeft !== (flippable && flipped) ? ["red", "blue"] : ["blue", "red"];

  function toggleFlipped() {
    const next = !flipped;
    setFlipped(next);
    try {
      localStorage.setItem(flippedStorageKey, next ? "1" : "0");
    } catch {
      // The flip still holds until the page reloads.
    }
  }

  return { sides, flipped, toggleFlipped };
}

/** The left alliance reads 1 to 3 down the page and the right one 3 to 1, mirroring the field. */
export function stationOrder<T>(items: T[], sideIndex: number): T[] {
  return sideIndex === 0 ? items : [...items].reverse();
}

/** Both alliances' scores, coloured, in the order the field puts them left to right. */
export function SideScores({ sides, red, blue }: { sides: AllianceSide[]; red: number; blue: number }) {
  const scores = { red, blue };
  return (
    <>
      <span className={`${sides[0]}-text`}>{scores[sides[0]]}</span>
      {" : "}
      <span className={`${sides[1]}-text`}>{scores[sides[1]]}</span>
    </>
  );
}
