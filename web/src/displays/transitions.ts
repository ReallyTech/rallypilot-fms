/**
 * Moves the audience display from one screen to the next. Everything moves, wipes or
 * scales; nothing laid over the video fades, because a half-transparent frame leaves
 * a ghost after chroma keying. Only text inside an opaque frame fades.
 */

export type SceneName =
  | "blank"
  | "logo"
  | "logo_backdrop"
  | "preview"
  | "preview_half"
  | "match"
  | "results"
  | "bracket"
  | "rankings"
  | "alliance_selection"
  | "break"
  | "message";

export interface SceneHost {
  /** The element of a mounted screen, if it is mounted. */
  scene: (name: SceneName) => HTMLElement | null;
  /** Renders exactly these screens and resolves once they are in the page. */
  mount: (names: SceneName[]) => Promise<void>;
  /** The element that stands in for a frame while it changes shape. */
  morph: () => HTMLElement | null;
  /** The 1920x1080 stage, to measure where things sit. */
  stage: () => HTMLElement | null;
}

/** The demo was approved at three quarters of its first speed. */
const pace = 0.75;
const stageWidth = 1920;
const stageCenterX = 960;
const stageCenterY = 540;
const logoWidth = 1200;

const ease = "cubic-bezier(.2,.8,.2,1)";
const easeIn = "cubic-bezier(.6,0,.8,.3)";
const easeBoth = "cubic-bezier(.55,0,.2,1)";
const bounce = "cubic-bezier(.3,1.7,.5,1)";

const SHUT_SIDEWAYS = "inset(0% 50% 0% 50%)";
const SHUT_LINE = "inset(50% 0% 50% 0%)";
const OPEN = "inset(0% 0% 0% 0%)";
const CLOCK_ONLY = "inset(0px 760px 0px 760px)";
const CLOCK_POINT = "inset(90px 880px 90px 880px)";
const BAR_FULL = "inset(0px 0px 0px 0px)";
const BOX_SHUT = "circle(0px at 50% 50%)";
const BOX_OPEN = "circle(560px at 50% 50%)";

type Rect = [left: number, top: number, width: number, height: number];
const fullFrame: Rect = [60, 60, 1800, 960];
const halfFrame: Rect = [60, 560, 1800, 480];
const scoreBar: Rect = [80, 870, 1760, 180];
/** How far the half preview drops to leave the screen. */
const halfDrop = 560;
/** How far the score bar drops below the screen. */
const barDrop = 240;
const scoreCountMs = 1000;

const scaled = (ms: number) => ms / pace;

function anim(
  element: Element,
  frames: Keyframe[],
  duration: number,
  options: { delay?: number; easing?: string } = {},
): Promise<void> {
  return element
    .animate(frames, {
      duration: scaled(duration),
      delay: scaled(options.delay ?? 0),
      easing: options.easing ?? ease,
      fill: "both",
    })
    .finished.then(
      () => undefined,
      () => undefined,
    );
}

const pause = (ms: number) => new Promise<void>((resolve) => window.setTimeout(resolve, scaled(ms)));

/**
 * Drops held transition animations, so the element shows its own style again. Animations
 * from the style sheet, such as a scrolling name, keep running.
 */
function settle(element: Element | null) {
  element
    ?.getAnimations({ subtree: true })
    .filter((animation) => !(animation instanceof CSSAnimation))
    .forEach((animation) => animation.cancel());
}

function show(element: HTMLElement | null) {
  if (element) {
    element.hidden = false;
  }
}

function hide(element: HTMLElement | null) {
  if (element) {
    settle(element);
    element.hidden = true;
  }
}

function boxFrames([left, top, width, height]: Rect): Keyframe {
  return { left: `${left}px`, top: `${top}px`, width: `${width}px`, height: `${height}px` };
}

/** Text slides in where its data-in attribute says. */
function contentIn(scene: HTMLElement, delay = 0, slide = 0): Promise<unknown> {
  const items = [...scene.querySelectorAll<HTMLElement>("[data-in]")];
  return Promise.all(
    items.map((item, index) => {
      const startFrom: Record<string, string> = {
        left: "translateX(-140px)",
        right: "translateX(140px)",
        "out-left": "translateX(90px)",
        "out-right": "translateX(-90px)",
        pop: "scale(.55)",
      };
      const from = slide ? `translateX(${slide}px)` : (startFrom[item.dataset.in ?? ""] ?? "translateY(28px)");
      return anim(item, [{ transform: from, opacity: 0 }, { transform: "none", opacity: 1 }], 380, {
        delay: delay + index * 45,
      });
    }),
  );
}

function contentOut(scene: HTMLElement, slide = 0): Promise<unknown> {
  const items = [...scene.querySelectorAll<HTMLElement>("[data-in]")];
  return Promise.all(
    items.map((item, index) =>
      anim(
        item,
        [{ transform: "none", opacity: 1 }, { transform: slide ? `translateX(${slide}px)` : "translateY(-14px)", opacity: 0 }],
        220,
        { delay: index * 14, easing: "ease-in" },
      ),
    ),
  );
}

/** Where an element sits on the stage in stage pixels, whatever the window scale. */
function stageBox(host: SceneHost, element: Element) {
  const stage = host.stage();
  const stageRect = stage?.getBoundingClientRect();
  const rect = element.getBoundingClientRect();
  const scale = stageRect && stageRect.width > 0 ? stageRect.width / stageWidth : 1;
  return {
    x: (rect.left - (stageRect?.left ?? 0)) / scale,
    y: (rect.top - (stageRect?.top ?? 0)) / scale,
    width: rect.width / scale,
    height: rect.height / scale,
  };
}

/** The transform that puts the big logo exactly over a small one. */
function logoOnto(host: SceneHost, smallLogo: Element): string {
  const box = stageBox(host, smallLogo);
  const centerX = box.x + box.width / 2;
  const centerY = box.y + box.height / 2;
  return `translate(${centerX - stageCenterX}px, ${centerY - stageCenterY}px) scale(${box.width / logoWidth})`;
}

// ---------- The red and blue split ----------

interface SplitBars {
  move: (from: (side: number) => string, to: (side: number) => string, duration: number, easing: string) => Promise<unknown>;
  remove: () => void;
}

/** Two bars standing on a centre line, red on the left and blue on the right. */
function splitBars(parent: HTMLElement, centerX: number, top: number, height: number): SplitBars {
  const barWidth = 36;
  const make = (left: number, color: string) => {
    const bar = document.createElement("div");
    bar.className = "split-bar";
    bar.style.cssText = `left:${left}px;top:${top}px;width:${barWidth}px;height:${height}px;background:${color}`;
    parent.append(bar);
    return bar;
  };
  const red = make(centerX - barWidth, "#d32f3a");
  const blue = make(centerX, "#1f6fd6");
  return {
    move: (from, to, duration, easing) =>
      Promise.all([
        anim(red, [{ transform: from(-1) }, { transform: to(-1) }], duration, { easing }),
        anim(blue, [{ transform: from(1) }, { transform: to(1) }], duration, { easing }),
      ]),
    remove: () => {
      red.remove();
      blue.remove();
    },
  };
}

const apart = (distance: number) => (side: number) => (distance ? `translateX(${side * distance}px)` : "none");
const apartScaled = (distance: number, height: number) => (side: number) =>
  `translateX(${side * distance}px) scaleY(${height})`;

async function logoSplit(scene: HTMLElement, direction: "in" | "out") {
  const art = scene.querySelector<HTMLElement>(".logo-art");
  const backdrop = scene.querySelector<HTMLElement>(".logo-bg");
  if (!art) {
    return;
  }
  // The bars travel to the logo's ends, or to the screen edges when a backdrop covers the video.
  const reach = backdrop ? stageCenterX : logoWidth / 2;
  const bars = backdrop ? splitBars(scene, stageCenterX, 0, 1080) : splitBars(scene, stageCenterX, 310, 460);
  const logoShare = logoWidth / 2 / reach;
  const covered = [art, backdrop].filter((element): element is HTMLElement => element !== null);
  covered.forEach((element) => {
    element.style.clipPath = direction === "in" ? SHUT_SIDEWAYS : OPEN;
  });
  try {
    if (direction === "in") {
      await bars.move(apartScaled(0, 0), apartScaled(0, 1), 220, ease);
      await Promise.all([
        bars.move(apart(0), apart(reach), 760, easeBoth),
        anim(art, [{ clipPath: SHUT_SIDEWAYS }, { clipPath: OPEN, offset: logoShare }, { clipPath: OPEN }], 760, { easing: easeBoth }),
        backdrop && anim(backdrop, [{ clipPath: SHUT_SIDEWAYS }, { clipPath: OPEN }], 760, { easing: easeBoth }),
      ]);
      await bars.move(apartScaled(reach, 1), apartScaled(reach, 0), 260, easeIn);
    } else {
      await bars.move(apartScaled(reach, 0), apartScaled(reach, 1), 220, ease);
      await Promise.all([
        bars.move(apart(reach), apart(0), 600, easeBoth),
        anim(art, [{ clipPath: OPEN }, { clipPath: OPEN, offset: 1 - logoShare }, { clipPath: SHUT_SIDEWAYS }], 600, { easing: easeBoth }),
        backdrop && anim(backdrop, [{ clipPath: OPEN }, { clipPath: SHUT_SIDEWAYS }], 600, { easing: easeBoth }),
      ]);
      await bars.move(apartScaled(0, 1), apartScaled(0, 0), 200, easeIn);
    }
  } finally {
    bars.remove();
    covered.forEach((element) => {
      settle(element);
      element.style.clipPath = direction === "in" ? "" : SHUT_SIDEWAYS;
    });
  }
}

/** A backdrop folds into the centre line when the logo flies off to another screen. */
function backdropAway(scene: HTMLElement): Promise<unknown> {
  const backdrop = scene.querySelector(".logo-bg");
  return backdrop ? anim(backdrop, [{ clipPath: OPEN }, { clipPath: SHUT_SIDEWAYS }], 380, { easing: easeIn }) : Promise.resolve();
}

function backdropBack(scene: HTMLElement): Promise<unknown> {
  const backdrop = scene.querySelector(".logo-bg");
  return backdrop
    ? anim(backdrop, [{ clipPath: SHUT_SIDEWAYS }, { clipPath: OPEN }], 520, { delay: 200, easing: easeBoth })
    : Promise.resolve();
}

function resetLogo(scene: HTMLElement) {
  scene.querySelectorAll<HTMLElement>(".logo-art, .logo-bg").forEach((element) => {
    element.style.clipPath = "";
  });
}

// ---------- Results ----------

function prepareScores(scene: HTMLElement) {
  scene.querySelectorAll("[data-count-up]").forEach((score) => score.dispatchEvent(new CustomEvent("scores:prepare")));
  const winner = scene.querySelector<HTMLElement>(".winner");
  if (winner) {
    winner.style.visibility = "hidden";
  }
}

/** The scores count up from zero, land with a bump, then the winner shows. */
async function revealScores(scene: HTMLElement) {
  const scores = [...scene.querySelectorAll("[data-count-up]")];
  scores.forEach((score) => score.dispatchEvent(new CustomEvent("scores:count", { detail: scaled(scoreCountMs) })));
  // Sound goes here later: a rising tick while counting, a hit when the scores land.
  await pause(scoreCountMs);
  await Promise.all(
    scores.map((score) => anim(score, [{ transform: "scale(1.35)" }, { transform: "none" }], 340, { easing: bounce })),
  );
  const winner = scene.querySelector<HTMLElement>(".winner");
  if (winner) {
    winner.style.visibility = "";
    await anim(winner, [{ transform: "scale(0)" }, { transform: "none" }], 320, { easing: bounce });
  }
  settle(scene);
}

async function resultsIn(scene: HTMLElement) {
  const frame = scene.querySelector<HTMLElement>(".frame");
  if (!frame) {
    return;
  }
  prepareScores(scene);
  const frameCenter = fullFrame[0] + fullFrame[2] / 2;
  const reach = fullFrame[2] / 2;
  const bars = splitBars(scene, frameCenter, fullFrame[1], fullFrame[3]);
  const content = contentIn(scene, 640);
  await Promise.all([
    bars.move(apartScaled(0, 0), apartScaled(0, 1), 220, ease),
    anim(frame, [{ clipPath: SHUT_SIDEWAYS }, { clipPath: SHUT_SIDEWAYS }], 220),
  ]);
  await Promise.all([
    bars.move(apart(0), apart(reach), 720, easeBoth),
    anim(frame, [{ clipPath: SHUT_SIDEWAYS }, { clipPath: OPEN }], 720, { easing: easeBoth }),
  ]);
  await Promise.all([bars.move(apartScaled(reach, 1), apartScaled(reach, 0), 240, easeIn), content]);
  bars.remove();
  settle(scene);
  await revealScores(scene);
}

/** A newer result replaces the one on screen. */
export async function replayResults(host: SceneHost) {
  const scene = host.scene("results");
  if (!scene) {
    return;
  }
  await contentOut(scene);
  prepareScores(scene);
  await contentIn(scene);
  settle(scene);
  await revealScores(scene);
}

// ---------- The half preview ----------

/** How long each alliance takes to cross from the screen edge to the centre line. */
const wingTravelMs = 640;
/** The share of the travel at which the two alliances meet in the middle. */
const wingHit = 0.74;

/**
 * Each alliance slides in from its own screen edge on a panel of its own, the two
 * panels meet at the centre with a small recoil, then the title drops in.
 */
async function halfPreviewIn(scene: HTMLElement) {
  const frame = scene.querySelector<HTMLElement>(".frame");
  if (!frame) {
    return;
  }
  const sides = [...frame.querySelectorAll<HTMLElement>(".lineup-side")];
  const head = frame.querySelector<HTMLElement>(".head");
  const leftAlliance = sides[0]?.classList.contains("blue") ? "blue" : "red";
  const rightAlliance = leftAlliance === "red" ? "blue" : "red";

  const makeWing = (position: "left" | "right", alliance: string) => {
    const wing = document.createElement("div");
    wing.className = `split-wing ${position} ${alliance}`;
    const edge = document.createElement("div");
    edge.className = "wing-edge";
    wing.append(edge);
    frame.prepend(wing);
    return wing;
  };
  const leftWing = makeWing("left", leftAlliance);
  const rightWing = makeWing("right", rightAlliance);
  const flash = document.createElement("div");
  flash.className = "split-flash";
  frame.append(flash);

  // The wings draw the frame while they travel, so the frame itself stays clear.
  frame.style.background = "transparent";
  frame.style.borderTopColor = "transparent";
  frame.style.overflow = "visible";

  const offscreen = stageCenterX;
  const recoil = 16;
  const arrive = (direction: number): Keyframe[] => [
    { transform: `translateX(${direction * offscreen}px)`, easing: "cubic-bezier(.4,0,.9,.55)" },
    { transform: "none", offset: wingHit, easing: "cubic-bezier(.2,.6,.4,1)" },
    { transform: `translateX(${direction * recoil}px)`, offset: 0.87, easing: "ease-in-out" },
    { transform: "none" },
  ];
  const hitMs = wingTravelMs * wingHit;
  try {
    await Promise.all([
      anim(leftWing, arrive(-1), wingTravelMs, { easing: "linear" }),
      anim(rightWing, arrive(1), wingTravelMs, { easing: "linear" }),
      sides[0] && anim(sides[0], arrive(-1), wingTravelMs, { easing: "linear" }),
      sides[1] && anim(sides[1], arrive(1), wingTravelMs, { easing: "linear" }),
      anim(flash, [{ transform: "scaleY(0)" }, { transform: "scaleY(1)", offset: 0.4 }, { transform: "scaleY(0)" }], 320, {
        delay: hitMs,
        easing: "ease-out",
      }),
      ...[...frame.querySelectorAll(".wing-edge")].map((edge) =>
        anim(edge, [{ transform: "scaleY(1)" }, { transform: "scaleY(0)" }], 260, { delay: hitMs + 220, easing: easeIn }),
      ),
      head &&
        anim(head, [{ transform: "translateY(-30px)", opacity: 0 }, { transform: "none", opacity: 1 }], 380, {
          delay: hitMs + 80,
        }),
    ]);
  } finally {
    leftWing.remove();
    rightWing.remove();
    flash.remove();
    frame.style.background = "";
    frame.style.borderTopColor = "";
    frame.style.overflow = "";
  }
}

// ---------- Entering and leaving one screen ----------

const panelScenes: SceneName[] = ["results", "bracket", "rankings", "alliance_selection"];
const isLogo = (name: SceneName) => name === "logo" || name === "logo_backdrop";

const isPreview = (name: SceneName) => name === "preview" || name === "preview_half";

/** Full-page screens share one frame; the half-page preview has its own. */
function isPanel(name: SceneName): boolean {
  return panelScenes.includes(name) || name === "preview";
}

async function enterScene(name: SceneName, scene: HTMLElement) {
  show(scene);
  if (isLogo(name)) {
    await logoSplit(scene, "in");
  } else if (name === "results") {
    await resultsIn(scene);
  } else if (name === "preview_half") {
    await halfPreviewIn(scene);
  } else if (isPanel(name)) {
    await Promise.all([
      anim(scene.querySelector(".frame")!, [{ clipPath: SHUT_LINE }, { clipPath: OPEN }], 460, { easing: easeBoth }),
      contentIn(scene, 360),
    ]);
  } else if (name === "match") {
    const bar = scene.querySelector(".bar")!;
    const content = contentIn(scene, 640);
    await anim(bar, [{ transform: `translateY(${barDrop}px)`, clipPath: CLOCK_ONLY }, { transform: "none", clipPath: CLOCK_ONLY }], 380);
    await Promise.all([anim(bar, [{ clipPath: CLOCK_ONLY }, { clipPath: BAR_FULL }], 460, { easing: easeBoth }), content]);
  } else if (name === "break" || name === "message") {
    await Promise.all([
      anim(scene.querySelector(".box")!, [{ clipPath: BOX_SHUT }, { clipPath: BOX_OPEN }], 560, { easing: easeBoth }),
      contentIn(scene, 320),
    ]);
  }
  settle(scene);
}

async function leaveScene(name: SceneName, scene: HTMLElement) {
  if (isLogo(name)) {
    await logoSplit(scene, "out");
  } else if (name === "preview_half") {
    await contentOut(scene);
    await anim(scene.querySelector(".frame")!, [{ transform: "none" }, { transform: `translateY(${halfDrop}px)` }], 420, { easing: easeIn });
  } else if (isPanel(name)) {
    await contentOut(scene);
    await anim(scene.querySelector(".frame")!, [{ clipPath: OPEN }, { clipPath: SHUT_LINE }], 380, { easing: easeBoth });
  } else if (name === "match") {
    const bar = scene.querySelector(".bar")!;
    await contentOut(scene);
    await anim(bar, [{ clipPath: BAR_FULL }, { clipPath: CLOCK_ONLY }], 380, { easing: easeBoth });
    await anim(
      bar,
      [{ transform: "none", clipPath: CLOCK_ONLY }, { transform: `translateY(${barDrop}px)`, clipPath: CLOCK_ONLY }],
      320,
      { easing: easeIn },
    );
  } else if (name === "break" || name === "message") {
    await contentOut(scene);
    await anim(scene.querySelector(".box")!, [{ clipPath: BOX_OPEN }, { clipPath: BOX_SHUT }], 420, { easing: easeBoth });
  }
  hide(scene);
}

// ---------- Direct links between screens ----------

async function logoToPanel(host: SceneHost, logoScene: HTMLElement, panelName: SceneName, panel: HTMLElement) {
  const wrap = logoScene.querySelector<HTMLElement>(".logo-wrap")!;
  const smallLogo = panel.querySelector<HTMLElement>(".head .mini-logo");
  if (!smallLogo) {
    await leaveScene("logo", logoScene);
    await enterScene(panelName, panel);
    return;
  }
  if (panelName === "results") {
    prepareScores(panel);
  }
  smallLogo.style.visibility = "hidden";
  show(panel);
  const target = logoOnto(host, smallLogo);
  await Promise.all([
    anim(wrap, [{ transform: "none" }, { transform: target }], 640, { easing: easeBoth }),
    backdropAway(logoScene),
    anim(panel.querySelector(".frame")!, [{ clipPath: SHUT_LINE }, { clipPath: OPEN }], 460, { delay: 220, easing: easeBoth }),
    contentIn(panel, 560),
  ]);
  smallLogo.style.visibility = "";
  hide(logoScene);
  settle(panel);
  if (panelName === "results") {
    await revealScores(panel);
  }
}

async function panelToLogo(host: SceneHost, panelName: SceneName, panel: HTMLElement, logoName: SceneName, logoScene: HTMLElement) {
  const wrap = logoScene.querySelector<HTMLElement>(".logo-wrap")!;
  const smallLogo = panel.querySelector<HTMLElement>(".head .mini-logo");
  if (!smallLogo) {
    await leaveScene(panelName, panel);
    await enterScene(logoName, logoScene);
    return;
  }
  const target = logoOnto(host, smallLogo);
  await contentOut(panel);
  resetLogo(logoScene);
  show(logoScene);
  smallLogo.style.visibility = "hidden";
  await Promise.all([
    anim(wrap, [{ transform: target }, { transform: "none" }], 640, { easing: easeBoth }),
    backdropBack(logoScene),
    anim(panel.querySelector(".frame")!, [{ clipPath: OPEN }, { clipPath: SHUT_LINE }], 420, { easing: easeBoth }),
  ]);
  smallLogo.style.visibility = "";
  hide(panel);
  settle(logoScene);
}

const panelOrder: SceneName[] = ["preview", "results", "rankings", "bracket", "alliance_selection"];

/** The frame stays put and only the contents slide across. */
async function panelSwap(from: SceneName, oldPanel: HTMLElement, to: SceneName, newPanel: HTMLElement) {
  const forward = panelOrder.indexOf(to) > panelOrder.indexOf(from);
  const slide = forward ? 120 : -120;
  // The header logo never moves, so the header stays out of the slide.
  const holdHeader = (panel: HTMLElement, held: boolean) => panel.querySelector(".head")?.toggleAttribute("data-in", !held);
  holdHeader(oldPanel, true);
  holdHeader(newPanel, true);
  try {
    await contentOut(oldPanel, -slide);
    if (to === "results") {
      prepareScores(newPanel);
    }
    show(newPanel);
    hide(oldPanel);
    await contentIn(newPanel, 0, slide);
  } finally {
    holdHeader(oldPanel, false);
    holdHeader(newPanel, false);
  }
  settle(newPanel);
  if (to === "results") {
    await revealScores(newPanel);
  }
}

/** The left and right halves of a frame, one per alliance. */
function frameHalves([left, top, width, height]: Rect): [Rect, Rect] {
  return [
    [left, top, width / 2, height],
    [left + width / 2, top, width / 2, height],
  ];
}

const barSideWidth = 760;
const barClockWidth = 240;
const barSides: [Rect, Rect] = [
  [scoreBar[0], scoreBar[1], barSideWidth, scoreBar[3]],
  [scoreBar[0] + barSideWidth + barClockWidth, scoreBar[1], barSideWidth, scoreBar[3]],
];
const frameTopBorder = 8;

/** The pieces that change between the preview's two halves and the score bar's two sides. */
function splitPieces(host: SceneHost, half: boolean, preview: HTMLElement, match: HTMLElement) {
  const frame = preview.querySelector<HTMLElement>(".frame")!;
  const bar = match.querySelector<HTMLElement>(".bar")!;
  const clock = match.querySelector<HTMLElement>(".bar-clock")!;
  const frameColor = getComputedStyle(frame).backgroundColor;
  const signal = getComputedStyle(frame).borderTopColor;
  const sideColors = [...match.querySelectorAll<HTMLElement>(".bar > .side")].map(
    (side) => getComputedStyle(side).backgroundColor,
  );
  const halves = frameHalves(half ? halfFrame : fullFrame);
  const parent = host.morph()?.parentElement ?? host.stage();

  const makePanels = () =>
    halves.map(() => {
      const panel = document.createElement("div");
      panel.className = "split-fold";
      panel.style.borderTop = `0px solid ${signal}`;
      parent?.append(panel);
      return panel;
    });

  // A preview half carries the frame's top line; a bar side has none.
  const asHalf = (index: number): Keyframe => ({
    ...boxFrames(halves[index]),
    backgroundColor: frameColor,
    borderTopWidth: `${frameTopBorder}px`,
  });
  const asSide = (index: number): Keyframe => ({
    ...boxFrames(barSides[index]),
    backgroundColor: sideColors[index] ?? frameColor,
    borderTopWidth: "0px",
  });
  return { bar, clock, makePanels, asHalf, asSide };
}

/** The preview splits in two, each half folds into its alliance's side, and the clock pops out between them. */
async function previewToMatch(host: SceneHost, half: boolean, preview: HTMLElement, match: HTMLElement) {
  const { bar, clock, makePanels, asHalf, asSide } = splitPieces(host, half, preview, match);
  await contentOut(preview);
  const panels = makePanels();
  hide(preview);
  try {
    await Promise.all(
      panels.map((panel, index) => anim(panel, [asHalf(index), asSide(index)], 600, { easing: easeBoth })),
    );
    // Between the two sides there is only video until the clock pops out.
    bar.style.background = "transparent";
    show(match);
  } finally {
    panels.forEach((panel) => panel.remove());
  }
  const content = contentIn(match, 160);
  await anim(clock, [{ transform: "scale(0)" }, { transform: "none" }], 420, { easing: bounce });
  bar.style.background = "";
  await content;
  settle(match);
}

async function matchToPreview(host: SceneHost, half: boolean, match: HTMLElement, preview: HTMLElement) {
  const { bar, clock, makePanels, asHalf, asSide } = splitPieces(host, half, preview, match);
  await contentOut(match);
  bar.style.background = "transparent";
  await anim(clock, [{ transform: "none" }, { transform: "scale(0)" }], 280, { easing: easeIn });
  const panels = makePanels();
  hide(match);
  bar.style.background = "";
  try {
    await Promise.all(
      panels.map((panel, index) => anim(panel, [asSide(index), asHalf(index)], 600, { easing: easeBoth })),
    );
    show(preview);
  } finally {
    panels.forEach((panel) => panel.remove());
  }
  await contentIn(preview);
  settle(preview);
}

async function logoToMatch(host: SceneHost, logoScene: HTMLElement, match: HTMLElement) {
  const wrap = logoScene.querySelector<HTMLElement>(".logo-wrap")!;
  const bar = match.querySelector(".bar")!;
  const smallLogo = match.querySelector<HTMLElement>(".bar-clock .mini-logo")!;
  smallLogo.style.visibility = "hidden";
  show(match);
  const target = logoOnto(host, smallLogo);
  await Promise.all([
    anim(wrap, [{ transform: "none" }, { transform: target }], 640, { easing: easeBoth }),
    backdropAway(logoScene),
    anim(bar, [{ clipPath: CLOCK_POINT }, { clipPath: CLOCK_ONLY }], 300, { delay: 380 }),
  ]);
  smallLogo.style.visibility = "";
  hide(logoScene);
  await Promise.all([anim(bar, [{ clipPath: CLOCK_ONLY }, { clipPath: BAR_FULL }], 460, { easing: easeBoth }), contentIn(match, 200)]);
  settle(match);
}

async function matchToLogo(host: SceneHost, match: HTMLElement, logoScene: HTMLElement) {
  const wrap = logoScene.querySelector<HTMLElement>(".logo-wrap")!;
  const bar = match.querySelector(".bar")!;
  const smallLogo = match.querySelector<HTMLElement>(".bar-clock .mini-logo")!;
  await contentOut(match);
  await anim(bar, [{ clipPath: BAR_FULL }, { clipPath: CLOCK_ONLY }], 380, { easing: easeBoth });
  const target = logoOnto(host, smallLogo);
  resetLogo(logoScene);
  show(logoScene);
  smallLogo.style.visibility = "hidden";
  await Promise.all([
    anim(wrap, [{ transform: target }, { transform: "none" }], 640, { easing: easeBoth }),
    backdropBack(logoScene),
    anim(bar, [{ clipPath: CLOCK_ONLY }, { clipPath: CLOCK_POINT }], 260, { easing: easeIn }),
  ]);
  smallLogo.style.visibility = "";
  hide(match);
  settle(logoScene);
}

function directLink(host: SceneHost, from: SceneName, to: SceneName): ((a: HTMLElement, b: HTMLElement) => Promise<void>) | null {
  if (isLogo(from) && isPanel(to)) return (a, b) => logoToPanel(host, a, to, b);
  if (isPanel(from) && isLogo(to)) return (a, b) => panelToLogo(host, from, a, to, b);
  if (isPanel(from) && isPanel(to)) return (a, b) => panelSwap(from, a, to, b);
  if (isPreview(from) && to === "match") return (a, b) => previewToMatch(host, from === "preview_half", a, b);
  if (from === "match" && isPreview(to)) return (a, b) => matchToPreview(host, to === "preview_half", a, b);
  if (isLogo(from) && to === "match") return (a, b) => logoToMatch(host, a, b);
  if (from === "match" && isLogo(to)) return (a, b) => matchToLogo(host, a, b);
  return null;
}

/** Plays one change of screen and leaves only the new screen mounted. */
export async function runTransition(host: SceneHost, from: SceneName, to: SceneName) {
  const shown = [from, to].filter((name) => name !== "blank");
  await host.mount(shown);
  const oldScene = from === "blank" ? null : host.scene(from);
  const newScene = to === "blank" ? null : host.scene(to);
  if (newScene) {
    newScene.hidden = true;
  }
  const link = oldScene && newScene ? directLink(host, from, to) : null;
  if (link && oldScene && newScene) {
    await link(oldScene, newScene);
  } else {
    if (oldScene) {
      await leaveScene(from, oldScene);
    }
    if (newScene) {
      await enterScene(to, newScene);
    }
  }
  if (newScene) {
    show(newScene);
    if (isLogo(to)) {
      resetLogo(newScene);
    }
  }
  await host.mount(to === "blank" ? [] : [to]);
}
