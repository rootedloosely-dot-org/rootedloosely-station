// Model answers are markdown. They are turned into DOM nodes with textContent only, never
// innerHTML: a model (or a page it summarized) must not be able to inject markup or script.
// Links are kept as plain text; the only clickable links on the station are the cited sources.
const INLINE = /`([^`\n]+)`|\*\*([^*\n]+?)\*\*|__([^_\n]+?)__|(?<![\w*])\*(?![\s*])([^*\n]+?)(?<!\s)\*(?![\w*])|(?<![\w_])_(?![\s_])([^_\n]+?)(?<!\s)_(?![\w_])|\[([^\]\n]+)\]\(([^)\s]+)\)/g;
export function inline(src) {
    const out = [];
    const text = (v) => {
        if (!v)
            return;
        const last = out[out.length - 1];
        if (last && last.t === "text")
            last.v += v;
        else
            out.push({ t: "text", v });
    };
    let at = 0;
    for (const m of src.matchAll(INLINE)) {
        text(src.slice(at, m.index));
        if (m[1] !== undefined)
            out.push({ t: "code", v: m[1] });
        else if (m[2] !== undefined || m[3] !== undefined)
            out.push({ t: "b", v: (m[2] ?? m[3]) });
        else if (m[4] !== undefined || m[5] !== undefined)
            out.push({ t: "i", v: (m[4] ?? m[5]) });
        else
            text(`${m[6]} (${m[7]})`);
        at = m.index + m[0].length;
    }
    text(src.slice(at));
    return out;
}
const BULLET = /^\s*[-*+•]\s+(.*)$/;
const NUMBER = /^\s*\d+[.)]\s+(.*)$/;
const HEADING = /^\s*#{1,6}\s+(.*?)\s*#*\s*$/;
const FENCE = /^\s*```/;
export function parse(src) {
    const lines = src.replace(/\r\n?/g, "\n").split("\n");
    const blocks = [];
    let para = [];
    const flush = () => {
        if (para.length)
            blocks.push({ k: "p", spans: inline(para.join("\n")) });
        para = [];
    };
    let i = 0;
    while (i < lines.length) {
        const line = lines[i] ?? "";
        if (FENCE.test(line)) {
            flush();
            const code = [];
            i++;
            while (i < lines.length && !FENCE.test(lines[i] ?? ""))
                code.push(lines[i++] ?? "");
            blocks.push({ k: "pre", code: code.join("\n") });
            i++;
            continue;
        }
        if (!line.trim()) {
            flush();
            i++;
            continue;
        }
        const hd = HEADING.exec(line);
        if (hd) {
            flush();
            blocks.push({ k: "h", spans: inline(hd[1] ?? "") });
            i++;
            continue;
        }
        const list = BULLET.test(line) ? { re: BULLET, k: "ul" } : NUMBER.test(line) ? { re: NUMBER, k: "ol" } : null;
        if (list) {
            flush();
            const items = [];
            let m;
            while (i < lines.length && (m = list.re.exec(lines[i] ?? ""))) {
                items.push(inline(m[1] ?? ""));
                i++;
            }
            blocks.push({ k: list.k, items });
            continue;
        }
        para.push(line);
        i++;
    }
    flush();
    return blocks;
}
function spans(el, ss) {
    for (const s of ss) {
        if (s.t === "text") {
            el.append(s.v);
            continue;
        }
        const tag = s.t === "b" ? "strong" : s.t === "i" ? "em" : "code";
        const n = document.createElement(tag);
        n.textContent = s.v;
        el.append(n);
    }
    return el;
}
export function render(src) {
    const frag = document.createDocumentFragment();
    for (const b of parse(src)) {
        if (b.k === "pre") {
            const pre = document.createElement("pre");
            pre.textContent = b.code;
            frag.append(pre);
        }
        else if (b.k === "ul" || b.k === "ol") {
            const list = document.createElement(b.k);
            for (const it of b.items)
                list.append(spans(document.createElement("li"), it));
            frag.append(list);
        }
        else if (b.k === "h" || b.k === "p") {
            frag.append(spans(document.createElement(b.k === "h" ? "h4" : "p"), b.spans));
        }
    }
    return frag;
}
