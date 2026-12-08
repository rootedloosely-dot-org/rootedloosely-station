export class ApiError extends Error {
    code;
    status;
    constructor(code, status) {
        super(code);
        this.code = code;
        this.status = status;
    }
}
async function call(method, path, body) {
    let res;
    try {
        res = await fetch(path, {
            method,
            headers: { "X-Station": "1", ...(body === undefined ? {} : { "Content-Type": "application/json" }) },
            body: body === undefined ? undefined : JSON.stringify(body),
            credentials: "same-origin",
        });
    }
    catch (e) {
        console.error("station: network error", method, path, e);
        throw new ApiError("network", 0);
    }
    const data = (await res.json().catch(() => ({})));
    if (!res.ok) {
        console.error("station: api error", method, path, res.status, data.error);
        throw new ApiError(data.error ?? "generic", res.status);
    }
    return data;
}
export const api = {
    state: () => call("GET", "/api/state"),
    start: (lang) => call("POST", "/api/start", { lang }),
    end: () => call("POST", "/api/end", {}),
    activity: () => call("POST", "/api/activity", {}),
    lang: (lang) => call("POST", "/api/lang", { lang }),
    mode: (mode) => call("POST", "/api/mode", { mode }),
    ask: (question) => call("POST", "/api/ask", { question }),
    send: (id, choice, query) => call("POST", "/api/send", { id, choice, query }),
    held: () => call("GET", "/api/held"),
    counters: () => call("GET", "/api/counters"),
};
