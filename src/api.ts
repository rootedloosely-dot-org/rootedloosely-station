export interface Source { n: number; title: string; url: string }
export interface Msg { role: "user" | "assistant"; text: string; sources?: Source[]; uncited?: boolean; sent?: string; mode: string }
export interface Pending { id: string; original: string; cleaned: string; removed: number; rewrote: boolean }
export interface State {
  active: boolean;
  lang?: "en" | "es";
  mode?: "searchless" | "grounded";
  idleSeconds?: number;
  idleTotal?: number;
  capSeconds?: number;
  searchAvailable: boolean;
  testClock?: boolean;
  searchName?: string;
  messages?: Msg[];
  pending?: Pending;
}
export interface HeldItem { key: string; value: unknown }
export interface HeldView { held: HeldItem[]; notHeld: string[]; idleSeconds: number; capSeconds: number }
export interface Counters { sessions: number; total_seconds: number; questions: number; details_kept_out: number }

export class ApiError extends Error {
  constructor(public code: string, public status: number) {
    super(code);
  }
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, {
      method,
      headers: { "X-Station": "1", ...(body === undefined ? {} : { "Content-Type": "application/json" }) },
      body: body === undefined ? undefined : JSON.stringify(body),
      credentials: "same-origin",
    });
  } catch (e) {
    console.error("station: network error", method, path, e);
    throw new ApiError("network", 0);
  }
  const data = (await res.json().catch(() => ({}))) as T & { error?: string };
  if (!res.ok) {
    console.error("station: api error", method, path, res.status, data.error);
    throw new ApiError(data.error ?? "generic", res.status);
  }
  return data;
}

export const api = {
  state: () => call<State>("GET", "/api/state"),
  start: (lang: string) => call<State>("POST", "/api/start", { lang }),
  end: () => call<{ ended: boolean }>("POST", "/api/end", {}),
  activity: () => call<{ idleSeconds: number; capSeconds: number }>("POST", "/api/activity", {}),
  lang: (lang: string) => call<State>("POST", "/api/lang", { lang }),
  mode: (mode: string) => call<State>("POST", "/api/mode", { mode }),
  ask: (question: string) => call<State & { pending?: Pending; rewriteFailed?: boolean }>("POST", "/api/ask", { question }),
  send: (id: string, choice: "asis" | "cleaned" | "edited", query: string) =>
    call<State>("POST", "/api/send", { id, choice, query }),
  held: () => call<HeldView>("GET", "/api/held"),
  counters: () => call<Counters>("GET", "/api/counters"),
};
