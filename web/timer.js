export const realClock = {
    now: () => Date.now(),
    every(fn) {
        // no-clocks: a shared kiosk must end an abandoned session with no event at all; this drives the visible idle countdown in the patron's browser.
        const id = window.setInterval(fn, 250);
        return () => window.clearInterval(id);
    },
};
/** A clock that only moves when advance() is called. Enabled with ?clock=fake, for tests. */
export function fakeClock() {
    let t = 1_000_000;
    const subs = new Set();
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
export function stageFor(remainingSeconds) {
    if (remainingSeconds <= FULL_AT)
        return "full";
    if (remainingSeconds <= PROMINENT_AT)
        return "prominent";
    if (remainingSeconds <= QUIET_AT)
        return "quiet";
    return "none";
}
const MARKS = [30, 20, 10, 5, 4, 3, 2, 1];
/** The announcement mark the countdown has reached, or null before the full-screen stage.
 *  Screen readers hear a message only when this changes, not on every second. */
export function markFor(remaining) {
    if (remaining > FULL_AT)
        return null;
    let best = MARKS[0];
    for (const m of MARKS)
        if (remaining <= m)
            best = m;
    return best;
}
/** Which limit ends the session first, and how long it has. */
export function nextEnd(now, d) {
    const idle = (d.idle - now) / 1000;
    const cap = (d.cap - now) / 1000;
    return cap <= idle ? { kind: "cap", seconds: cap } : { kind: "idle", seconds: idle };
}
