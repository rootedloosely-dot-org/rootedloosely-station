export type Stage = "none" | "quiet" | "prominent" | "full";
export type Kind = "idle" | "cap";

export interface Clock {
  now(): number;
  /** Calls fn on every tick; returns a stop function. */
  every(fn: () => void): () => void;
}

export const realClock: Clock = {
  now: () => Date.now(),
  every(fn) {
    // no-clocks: a shared kiosk must end an abandoned session with no event at all; this drives the visible idle countdown in the patron's browser.
    const id = window.setInterval(fn, 250);
    return () => window.clearInterval(id);
  },
};

/** A clock that only moves when advance() is called. Enabled with ?clock=fake, for tests. */
export function fakeClock(): Clock & { advance(ms: number): void } {
  let t = 1_000_000;
  const subs = new Set<() => void>();
  return {
    now: () => t,
    every(fn) {
      subs.add(fn);
      return () => subs.delete(fn);
    },
    advance(ms) {
      t += ms;
      subs.forEach((fn) => fn());
    },
  };
}

export const QUIET_AT = 180;
export const PROMINENT_AT = 120;
export const FULL_AT = 30;

export function stageFor(remainingSeconds: number): Stage {
  if (remainingSeconds <= FULL_AT) return "full";
  if (remainingSeconds <= PROMINENT_AT) return "prominent";
  if (remainingSeconds <= QUIET_AT) return "quiet";
  return "none";
}

const MARKS = [30, 20, 10, 5, 4, 3, 2, 1];

/** The announcement mark the countdown has reached, or null before the full-screen stage.
 *  Screen readers hear a message only when this changes, not on every second. */
export function markFor(remaining: number): number | null {
  if (remaining > FULL_AT) return null;
  let best = MARKS[0]!;
  for (const m of MARKS) if (remaining <= m) best = m;
  return best;
}

export interface Deadlines { idle: number; cap: number }

/** Which limit ends the session first, and how long it has. */
export function nextEnd(now: number, d: Deadlines): { kind: Kind; seconds: number } {
  const idle = (d.idle - now) / 1000;
  const cap = (d.cap - now) / 1000;
  return cap <= idle ? { kind: "cap", seconds: cap } : { kind: "idle", seconds: idle };
}
