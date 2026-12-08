import { api, ApiError, type HeldView, type Msg, type Pending, type State } from "./api.js";
import { services } from "./compare.js";
import { render as renderMarkdown } from "./md.js";
import { heldText, notHeldText, t, type Key, type Lang } from "./i18n.js";
import { fakeClock, markFor, nextEnd, realClock, stageFor, type Clock, type Deadlines, type Kind } from "./timer.js";

type Child = Node | string | null | false | undefined;

function h<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  props: Record<string, unknown> = {},
  ...kids: Child[]
): HTMLElementTagNameMap[K] {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (v === undefined || v === null) continue;
    if (k.startsWith("aria-")) el.setAttribute(k, String(v));
    else if (v === false) continue;
    else if (k === "class") el.className = String(v);
    else if (k.startsWith("on") && typeof v === "function") el.addEventListener(k.slice(2), v as EventListener);
    else el.setAttribute(k, v === true ? "" : String(v));
  }
  for (const c of kids) if (c) el.append(c);
  return el;
}

function put(el: HTMLElement, ...kids: Child[]): void {
  el.replaceChildren(...(kids.filter(Boolean) as (Node | string)[]));
}

const app = document.getElementById("app")!;
let clock: Clock = realClock;

// Everything the page knows about a patron lives in this object and is replaced on every end.
let lang: Lang = "en";
let state: State = { active: false, searchAvailable: false };
let deadlines: Deadlines = { idle: 0, cap: 0 };
let notice: Key | null = null;
let busy = false;
let errorKey: Key | null = null;
let tab: "ask" | "held" = "ask";
let editing = false;
let held: HeldView | null = null;
let stopTicker: (() => void) | null = null;
let lastActivityPost = 0;
let lastMark: number | null = null;
let ending = false;
let activityHandlers: (() => void) | null = null;

const T = (k: Key, v?: Record<string, string | number>) => t(lang, k, v);

function wipeClient(): void {
  stopTicker?.();
  stopTicker = null;
  activityHandlers?.();
  activityHandlers = null;
  state = { active: false, searchAvailable: state.searchAvailable };
  held = null;
  busy = false;
  errorKey = null;
  tab = "ask";
  editing = false;
  lastMark = null;
  app.replaceChildren();
}

async function showStart(): Promise<void> {
  wipeClient();
  let counterLine: string | null = null;
  try {
    const c = await api.counters();
    counterLine = String(c.details_kept_out);
  } catch {
    counterLine = null;
  }
  const noticeEl = notice
    ? h("p", { class: "notice", role: "status" }, T(notice))
    : null;
  const startBtn = (l: Lang, k: Key) =>
    h("button", { class: "btn big primary", type: "button", lang: l, onclick: () => void begin(l) }, t(l, k));
  const first = startBtn("en", "start_en");
  app.replaceChildren(
    h(
      "main",
      { class: "start" },
      h("h1", {}, t("en", "title") + " · " + t("es", "title")),
      noticeEl,
      h("p", { class: "lead" }, T("tagline")),
      h("p", { id: "ai-disclosure" }, t("en", "ai_disclosure"), h("br"), h("span", { lang: "es" }, t("es", "ai_disclosure"))),
      h("p", {}, t("en", "start_blurb")),
      h("p", { lang: "es" }, t("es", "start_blurb")),
      h("div", { class: "row" }, first, startBtn("es", "start_es")),
      counterLine !== null &&
        h("p", { class: "meta" }, t("en", "counter_line", { n: counterLine }), h("br"), h("span", { lang: "es" }, t("es", "counter_line", { n: counterLine }))),
    ),
  );
  notice = null;
  first.focus();
}

async function begin(l: Lang): Promise<void> {
  lang = l;
  try {
    state = await api.start(l);
  } catch (e) {
    notice = e instanceof ApiError && e.code === "network" ? "err_network" : "err_generic";
    await showStart();
    return;
  }
  syncDeadlines(state.idleSeconds ?? 0, state.capSeconds ?? 0);
  lastMark = null;
  buildShell();
  startTicker();
  watchActivity();
}

function syncDeadlines(idle: number, cap: number): void {
  const now = clock.now();
  deadlines = { idle: now + idle * 1000, cap: now + cap * 1000 };
}

// ---------- shell ----------

let overlay: HTMLElement;
let banner: HTMLElement;
let live: HTMLElement;
let panel: HTMLElement;
let endBtn: HTMLButtonElement;

function buildShell(): void {
  endBtn = h("button", { class: "btn end", type: "button", id: "end-session", onclick: () => void endSession("end") },
    h("span", { class: "end-main" }, T("end_button")), h("span", { class: "end-hint" }, T("end_hint"))) as HTMLButtonElement;
  banner = h("div", { class: "banner", role: "status", "aria-live": "polite", hidden: true });
  live = h("div", { class: "sr-only", "aria-live": "assertive", "aria-atomic": "true", id: "countdown-live" });
  overlay = h("div", { class: "overlay", id: "countdown", hidden: true, role: "alertdialog", "aria-modal": "true", "aria-labelledby": "ov-h" });
  panel = h("div", { class: "panel" });

  const langBtn = h("button", { class: "btn", type: "button", id: "lang-switch", onclick: () => void switchLang() }, T("lang_switch"));
  const header = h("header", { class: "top" },
    h("div", { class: "brand" }, h("strong", {}, T("title")), h("span", { class: "meta", id: "ai-disclosure" }, T("ai_disclosure"))),
    h("div", { class: "top-actions" }, langBtn, endBtn));
  const tabs = h("nav", { class: "tabs", "aria-label": "sections" },
    tabBtn("ask", "tab_ask"), tabBtn("held", "tab_held"));
  app.replaceChildren(header, banner, tabs, panel, overlay, live);
  renderPanel();
}

function tabBtn(id: "ask" | "held", k: Key): HTMLElement {
  return h("button", {
    class: "btn tab", type: "button", id: "tab-" + id, "aria-pressed": tab === id,
    onclick: () => { tab = id; if (id === "held") void loadHeld(); renderAll(); },
  }, T(k));
}

function renderAll(): void {
  if (!state.active) return;
  buildShell();
  updateTimerUi();
}

async function switchLang(): Promise<void> {
  const next: Lang = lang === "en" ? "es" : "en";
  try {
    state = { ...state, ...(await api.lang(next)) };
    lang = next;
  } catch (e) {
    return handleError(e);
  }
  renderAll();
}

// ---------- ask panel ----------

function renderPanel(): void {
  if (tab === "held") return renderHeld();
  const modeBtn = (m: "searchless" | "grounded", k: Key, off: boolean) =>
    h("button", {
      class: "btn mode", type: "button", id: "mode-" + m, "aria-pressed": state.mode === m, disabled: off,
      onclick: () => void setMode(m),
    }, T(k));
  const grounded = state.mode === "grounded";
  const modes = h("section", { class: "modes", "aria-labelledby": "mode-h" },
    h("h2", { id: "mode-h" }, T("mode_label")),
    h("div", { class: "row" }, modeBtn("searchless", "mode_searchless", false), modeBtn("grounded", "mode_grounded", !state.searchAvailable)),
    h("p", { class: "meta", id: "mode-desc" }, T(grounded ? "mode_grounded_desc" : "mode_searchless_desc")),
    !state.searchAvailable && h("p", { class: "meta" }, T("mode_grounded_off")));

  const msgs = h("section", { class: "msgs", "aria-live": "polite", "aria-label": T("tab_ask") },
    ...(state.messages ?? []).map(renderMsg));
  const pend = state.pending && grounded ? renderPending(state.pending) : null;

  const ta = h("textarea", { id: "question", rows: 3, maxlength: 1000, "aria-label": T("ask_label"), disabled: busy || !!pend }) as HTMLTextAreaElement;
  ta.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); void ask(ta); }
  });
  const form = h("form", { class: "composer", onsubmit: (e: Event) => { e.preventDefault(); void ask(ta); } },
    h("label", { for: "question" }, T("ask_label")), ta,
    h("button", { class: "btn primary big", type: "submit", id: "ask-btn", disabled: busy || !!pend }, T("ask_button")));

  put(panel, modes, msgs, pend, busy ? h("p", { class: "meta", role: "status" }, T("thinking")) : null, errorEl(), form);
  msgs.scrollTop = msgs.scrollHeight;
  document.getElementById("question")?.focus({ preventScroll: true });
}

function errorEl(): HTMLElement | null {
  return errorKey ? h("p", { class: "error", role: "alert", id: "error" }, T(errorKey)) : null;
}

function renderMsg(m: Msg): HTMLElement {
  const mine = m.role === "user";
  const text = mine ? h("p", { class: "text" }, m.text) : h("div", { class: "text md" }, renderMarkdown(m.text));
  const body: Child[] = [h("strong", {}, mine ? T("you") : T("assistant")), text];
  if (!mine && m.mode === "searchless") body.push(h("p", { class: "meta" }, T("note_searchless")));
  if (!mine && m.mode === "grounded") {
    if (m.sent) body.push(h("p", { class: "meta" }, T("sent_line") + " ", h("code", {}, m.sent)));
    body.push(h("p", { class: "meta" }, T("sources")));
    if (m.uncited) body.push(h("p", { class: "meta" }, T("sources_all")));
    body.push(h("ol", { class: "sources" }, ...(m.sources ?? []).map((s) =>
      h("li", { value: s.n }, h("a", { href: s.url, target: "_blank", rel: "noopener noreferrer" }, s.title || s.url)))));
  }
  return h("article", { class: "msg " + (mine ? "mine" : "theirs") }, ...body);
}

function renderPending(p: Pending): HTMLElement {
  const same = p.cleaned === p.original;
  const detail = same
    ? T("pending_cleaned_same")
    : T(p.rewrote ? "pending_cleaned_n" : "pending_cleaned_n_norewrite", { n: p.removed });
  const editBox = editing
    ? h("div", {},
        h("label", { for: "edit-q" }, T("edit_label")),
        h("textarea", { id: "edit-q", rows: 2, maxlength: 300 }, p.cleaned),
        h("button", { class: "btn primary", type: "button", id: "send-edited", onclick: () => {
          const v = (document.getElementById("edit-q") as HTMLTextAreaElement).value;
          void send(p, "edited", v);
        } }, T("send_edited")))
    : null;
  return h("section", { class: "pending", "aria-labelledby": "pend-h" },
    h("h2", { id: "pend-h" }, T("pending_heading")),
    h("p", {}, T("pending_intro")),
    h("pre", { id: "outgoing-original", class: "query" }, p.original),
    h("p", {}, T("pending_cleaned")),
    h("pre", { id: "outgoing-cleaned", class: "query" }, p.cleaned),
    h("p", { class: "meta" }, detail),
    h("p", { class: "meta" }, T("pending_caveat")),
    state.searchName === "brave" && h("p", { class: "meta", id: "search-who" }, T("search_who_brave")),
    state.searchName === "perplexity" && h("p", { class: "meta", id: "search-who" }, T("search_who_perplexity")),
    h("div", { class: "row" },
      h("button", { class: "btn big", type: "button", id: "send-asis", onclick: () => void send(p, "asis", p.original) }, T("send_asis")),
      h("button", { class: "btn big primary", type: "button", id: "send-cleaned", onclick: () => void send(p, "cleaned", p.cleaned) }, T("send_cleaned")),
      h("button", { class: "btn big", type: "button", id: "send-edit", onclick: () => { editing = true; renderPanel(); } }, T("send_edit")),
      h("button", { class: "btn", type: "button", id: "send-cancel", onclick: () => void setMode("grounded") }, T("send_cancel"))),
    editBox);
}

async function setMode(m: "searchless" | "grounded"): Promise<void> {
  try {
    state = { ...state, ...(await api.mode(m)), pending: undefined };
    errorKey = null;
    editing = false;
  } catch (e) {
    return handleError(e);
  }
  renderPanel();
}

async function ask(ta: HTMLTextAreaElement): Promise<void> {
  const q = ta.value.trim();
  if (!q || busy) return;
  busy = true; errorKey = null;
  renderPanel();
  try {
    const r = await api.ask(q);
    state = { ...state, ...r, pending: r.pending ?? undefined };
    if (r.pending) editing = false;
  } catch (e) {
    busy = false;
    return handleError(e);
  }
  busy = false;
  renderPanel();
  syncFromActivity();
}

async function send(p: Pending, choice: "asis" | "cleaned" | "edited", query: string): Promise<void> {
  if (busy) return;
  busy = true; errorKey = null; editing = false;
  renderPanel();
  try {
    state = { ...state, ...(await api.send(p.id, choice, query)), pending: undefined };
  } catch (e) {
    busy = false;
    if (e instanceof ApiError && (e.code === "no_results" || e.code === "search_failed")) {
      state = { ...state, pending: p };
    }
    return handleError(e);
  }
  busy = false;
  renderPanel();
  syncFromActivity();
}

function syncFromActivity(): void {
  void api.activity().then((a) => syncDeadlines(a.idleSeconds, a.capSeconds)).catch(() => undefined);
}

// ---------- held panel ----------

async function loadHeld(): Promise<void> {
  try {
    held = await api.held();
    syncDeadlines(held.idleSeconds, held.capSeconds);
  } catch (e) {
    return handleError(e);
  }
  if (tab === "held") renderPanel();
}

function fmtValue(key: string, v: unknown): string | Node {
  if (v === null || v === undefined || v === "" || (Array.isArray(v) && v.length === 0)) return T("held_value_none");
  if (key === "started" || key === "last_active") return new Date(String(v)).toLocaleString(lang);
  if (key === "conversation") {
    const msgs = v as Msg[];
    return h("details", {}, h("summary", {}, T("held_msgs", { n: msgs.length })),
      h("ul", {}, ...msgs.map((m) => h("li", {}, (m.role === "user" ? T("you") : T("assistant")) + ": " + m.text))));
  }
  if (key === "pending_search") {
    const p = v as Pending;
    return h("code", {}, p.original + " → " + p.cleaned);
  }
  return String(v);
}

function renderHeld(): void {
  const items = held?.held ?? [];
  const texts = heldText[lang];
  const dl = h("dl", { class: "held-list", id: "held-list" },
    ...items.flatMap((it) => {
      const x = texts[it.key];
      return [
        h("dt", {}, x?.label ?? it.key),
        h("dd", { "data-key": it.key }, fmtValue(it.key, it.value), h("p", { class: "meta" }, x?.why ?? "")),
      ];
    }));
  const timers = held && h("p", { class: "meta" },
    `${T("held_idle_in")} ${fmtDuration(held.idleSeconds)} · ${T("held_cap_in")} ${fmtDuration(held.capSeconds)}`);
  const nh = notHeldText[lang];
  const notHeldList = h("dl", { class: "held-list", id: "not-held" },
    ...(held?.notHeld ?? []).flatMap((k) => [h("dt", {}, nh[k]?.label ?? k), h("dd", {}, h("p", { class: "meta" }, nh[k]?.why ?? ""))]));
  const cards = services[lang].map((s) =>
    h("article", { class: "card" + (s.id === "station" ? " ours" : ""), id: "svc-" + s.id },
      h("h3", {}, s.name),
      h("h4", {}, T("collects")), h("p", {}, s.collects),
      h("h4", {}, T("uses")), h("p", {}, s.uses),
      s.links.length > 0 && h("p", { class: "meta" }, T("links") + ": ",
        ...s.links.flatMap((l, i) => [i ? " · " : "", h("a", { href: l.url, target: "_blank", rel: "noopener noreferrer" }, l.label)]))));
  put(panel, 
    h("section", {},
      h("h2", {}, T("held_heading")),
      h("p", {}, T("held_intro")),
      h("button", { class: "btn", type: "button", id: "held-refresh", onclick: () => void loadHeld() }, T("held_refresh")),
      timers, dl,
      h("h3", {}, T("not_held_heading")), notHeldList),
    h("section", {}, h("h2", {}, T("compare_heading")), h("p", {}, T("compare_intro")), h("div", { class: "cards" }, ...cards)),
    errorEl());
}

function fmtDuration(s: number): string {
  const m = Math.floor(s / 60);
  return m > 0 ? `${m} min ${s % 60} s` : `${s} s`;
}

// ---------- session safety ----------

async function endSession(why: "end" | Kind): Promise<void> {
  if (ending) return;
  ending = true;
  let failed = false;
  try {
    await api.end();
  } catch (e) {
    if (!(e instanceof ApiError && (e.status === 410 || e.status === 401))) {
      failed = true;
      console.error("station: end failed", e);
    }
  }
  notice = failed ? "err_end_failed" : why === "idle" ? "notice_idle" : why === "cap" ? "notice_cap" : "notice_end";
  ending = false;
  await showStart();
}

function handleError(e: unknown): void {
  if (e instanceof ApiError && (e.code === "ended" || e.code === "no_session")) {
    notice = "notice_lost";
    void showStart();
    return;
  }
  const code = e instanceof ApiError ? e.code : "generic";
  errorKey = errKey(code);
  renderPanel();
}

function errKey(code: string): Key {
  const k = `err_${code}`;
  const known: Key[] = ["err_no_session", "err_ended", "err_bad_question", "err_bad_query", "err_model_failed", "err_search_failed",
    "err_no_results", "err_preview_mismatch", "err_search_not_configured", "err_network", "err_end_failed", "err_generic"];
  return (known as string[]).includes(k) ? (k as Key) : "err_generic";
}

function startTicker(): void {
  stopTicker = clock.every(tick);
  tick();
}

function tick(): void {
  if (!state.active || ending) return;
  const { kind, seconds } = nextEnd(clock.now(), deadlines);
  if (seconds <= 0) {
    void endSession(kind);
    return;
  }
  updateTimerUi();
}

function updateTimerUi(): void {
  if (!state.active || !banner) return;
  const { kind, seconds } = nextEnd(clock.now(), deadlines);
  const stage = stageFor(seconds);
  const cap = kind === "cap";
  banner.hidden = stage === "none" || stage === "full";
  banner.className = "banner " + (stage === "prominent" ? "prominent" : "quiet");
  if (!banner.hidden) {
    const text = stage === "prominent"
      ? T(cap ? "warn_prominent_cap" : "warn_prominent", { t: fmtDuration(Math.ceil(seconds)) })
      : T(cap ? "warn_quiet_cap" : "warn_quiet");
    if (banner.textContent !== text) banner.textContent = text;
  }
  const wasHidden = overlay.hidden;
  overlay.hidden = stage !== "full";
  if (stage === "full") {
    const n = Math.ceil(seconds);
    if (wasHidden) {
      overlay.replaceChildren(
        h("div", { class: "ov-box" },
          h("h2", { id: "ov-h" }, T("full_heading")),
          h("p", {}, T(cap ? "full_body_cap" : "full_body")),
          h("p", { class: "ov-num", id: "ov-num", "aria-hidden": "true" }, String(n)),
          h("p", {}, T("full_seconds")),
          h("div", { class: "row" },
            !cap && h("button", { class: "btn big primary", type: "button", id: "ov-keep", onclick: () => keepAlive() }, T("full_keep")),
            h("button", { class: "btn big", type: "button", id: "ov-end", onclick: () => void endSession("end") }, T("full_end")))));
      (document.getElementById(cap ? "ov-end" : "ov-keep") as HTMLElement | null)?.focus();
    } else {
      const num = document.getElementById("ov-num");
      if (num) num.textContent = String(n);
    }
    const mark = markFor(seconds);
    if (mark !== null && mark !== lastMark) {
      lastMark = mark;
      live.textContent = `${T(cap ? "full_body_cap" : "full_body")} ${n} ${T("full_seconds")}`;
    }
  } else {
    lastMark = null;
    if (live.textContent) live.textContent = "";
  }
}

function keepAlive(): void {
  deadlines = { ...deadlines, idle: clock.now() + (state.idleTotal ?? 0) * 1000 };
  updateTimerUi();
  postActivity();
}

function postActivity(): void {
  lastActivityPost = Date.now();
  api.activity().then((a) => {
    if (!state.active || ending) return;
    syncDeadlines(a.idleSeconds, a.capSeconds);
    updateTimerUi();
  }).catch((e) => {
    if (!state.active || ending) return;
    if (e instanceof ApiError && (e.code === "ended" || e.code === "no_session")) return handleError(e);
    console.error("station: activity ping failed", e);
  });
}

function watchActivity(): void {
  let pending = 0;
  const onActivity = (e: Event): void => {
    if (!state.active || ending) return;
    // A press inside the countdown is a choice, not activity: counting it would hide the overlay on
    // pointerdown, so the release lands on whatever is underneath. "Keep going" extends by its own click.
    if (e.target instanceof Element && e.target.closest("#countdown")) return;
    const { kind, seconds } = nextEnd(clock.now(), deadlines);
    // The absolute cap cannot be extended by activity; only the idle clock restarts.
    deadlines = { ...deadlines, idle: clock.now() + (state.idleTotal ?? 0) * 1000 };
    if (kind === "idle" || seconds > 0) updateTimerUi();
    if (Date.now() - lastActivityPost > 5000) postActivity();
    else if (!pending) {
      pending = window.setTimeout(() => { pending = 0; postActivity(); }, 5000);
    }
  };
  const events = ["pointerdown", "keydown", "wheel", "touchstart", "input"] as const;
  for (const ev of events) document.addEventListener(ev, onActivity, { passive: true });
  activityHandlers = () => {
    for (const ev of events) document.removeEventListener(ev, onActivity);
    if (pending) clearTimeout(pending);
  };
}

void (async () => {
  try {
    const s = await api.state();
    if (s.testClock && new URLSearchParams(location.search).get("clock") === "fake") {
      clock = fakeClock();
      (window as unknown as { __clock: Clock }).__clock = clock;
    }
    if (s.active && s.lang) {
      state = s;
      lang = s.lang;
      syncDeadlines(s.idleSeconds ?? 0, s.capSeconds ?? 0);
      buildShell();
      startTicker();
      watchActivity();
      return;
    }
    state = s;
  } catch {
    notice = "err_network";
  }
  await showStart();
})();
