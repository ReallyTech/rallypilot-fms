import catalog from "./messages.json";

/**
 * The back end sends every message in English, with a code where it can. The
 * console shows the Chinese from the shared catalog: by code when one comes with
 * the message, otherwise by matching the English sentence. Anything the catalog
 * does not know is shown as it came.
 */
interface CatalogEntry {
  en: string;
  zh: string;
}

const entries = catalog as Record<string, CatalogEntry>;

type Params = Record<string, unknown>;

const placeholderPattern = /\{([a-z]+)\}/g;

function fill(template: string, params: Params): string {
  return template.replace(placeholderPattern, (whole, name: string) =>
    name in params ? translate(String(params[name])) : whole,
  );
}

/** A catalog sentence by code, or the fallback when the code is unknown. */
export function translateCode(code: string, params: Params = {}, fallback = code): string {
  const entry = entries[code];
  return entry ? fill(entry.zh, params) : translate(fallback);
}

interface Pattern {
  names: string[];
  expression: RegExp;
  zh: string;
}

function escapeRegExp(text: string): string {
  return text.replace(/[.*+?^$()|[\]\\]/g, "\\$&");
}

/**
 * English sentences with placeholders become patterns, the most literal text first
 * so "Router: sign-in failed" wins over "Router: {call}: {error}". A sentence that
 * is nothing but placeholders would match anything and is left to its code.
 */
const patterns: Pattern[] = Object.values(entries)
  .filter((entry) => entry.en.replace(placeholderPattern, "").trim() !== "")
  .map((entry) => {
    const names: string[] = [];
    const source = entry.en
      .split(placeholderPattern)
      .map((part, index) => {
        if (index % 2 === 1) {
          names.push(part);
          return "(.+?)";
        }
        return escapeRegExp(part);
      })
      .join("");
    return { names, expression: new RegExp(`^${source}$`, "s"), zh: entry.zh };
  })
  .sort((first, second) => second.expression.source.length - first.expression.source.length);

/**
 * Where a raw network error from Go starts inside a message, such as
 * Get "http://…": dial tcp …: connection refused. Everything from there on is
 * library text an operator cannot act on.
 */
const rawErrorStart =
  /(?:(?:Get|Post|Put|Patch|Delete|Head) "[^"]*": |(?:dial|read|write) (?:tcp|udp)|lookup \S+|net\/http: |context deadline exceeded|missing address|unsupported protocol scheme|http: no Host)/;

/** The reason for a raw network error, by the words it ends with. */
const rawErrorReasons: [RegExp, string][] = [
  [/no Host in request URL|unsupported protocol scheme|missing protocol scheme|missing address|invalid URL|first path segment/i, "位址不完整，請填完整位址，例如 http://10.0.100.2"],
  [/i\/o timeout|deadline exceeded|Client\.Timeout|timed out/i, "等候回應逾時"],
  [/connection refused|actively refused/i, "對方拒絕連線，服務可能沒有啟動"],
  [/no such host|server misbehaving/i, "找不到這個主機名稱"],
  [/network is unreachable|no route to host|host is down|unreachable/i, "網路不通"],
  [/connection reset|forcibly closed|broken pipe|EOF/i, "連線中斷"],
  [/x509|certificate|tls:/i, "安全憑證有問題"],
];

/** Raw errors behind the reasons shown lately, so an error box can offer them as details. */
const rawDetails = new Map<string, string>();
const rawDetailLimit = 50;

/** Puts a Chinese reason in place of a raw network error, keeping the raw text for details. */
function explainRawError(text: string): string {
  const found = rawErrorStart.exec(text);
  if (!found) return text;
  const raw = text.slice(found.index);
  const reason = rawErrorReasons.find(([pattern]) => pattern.test(raw))?.[1] ?? "連線失敗";
  const explained = text.slice(0, found.index) + reason;
  rawDetails.delete(explained);
  rawDetails.set(explained, raw);
  if (rawDetails.size > rawDetailLimit) rawDetails.delete(rawDetails.keys().next().value as string);
  return explained;
}

/** The raw network error behind a message shown to the operator, if it hid one. */
export function rawErrorDetail(message: string): string {
  for (const [explained, raw] of [...rawDetails].reverse()) {
    if (message.includes(explained)) return raw;
  }
  return "";
}

/** Lists the back end joins with "; " are translated item by item. */
const listSeparator = "; ";

/**
 * The console's sentence for an English message from the back end. When several
 * sentences fit, as "Router: R3: Router: …" fits both the station and the status
 * sentence, the one whose first value is shortest is the outermost, so it wins.
 */
export function translate(text: string | null | undefined): string {
  if (!text) return "";
  let best: { pattern: Pattern; values: string[] } | undefined;
  for (const pattern of patterns) {
    const found = pattern.expression.exec(text);
    if (!found) continue;
    const values = found.slice(1);
    if (!best || (values[0]?.length ?? 0) < (best.values[0]?.length ?? 0)) best = { pattern, values };
  }
  if (best) {
    const params: Params = {};
    best.pattern.names.forEach((name, index) => {
      params[name] = best.values[index];
    });
    return fill(best.pattern.zh, params);
  }
  if (text.includes(listSeparator)) {
    return text.split(listSeparator).map(translate).join("；");
  }
  return explainRawError(text);
}

/** The parts of an RFC 9457 problem the console reads. */
export interface Problem {
  code?: string;
  params?: Params;
  detail?: string;
  message?: string;
}

/** A problem's message for the person at the screen. */
export function problemMessage(problem: Problem | null | undefined, fallback: string): string {
  if (problem?.code) return translateCode(problem.code, problem.params ?? {}, problem.detail ?? fallback);
  const text = problem?.message ?? problem?.detail;
  return text ? translate(text) : fallback;
}
