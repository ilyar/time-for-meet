type Child = Node | string | null | undefined | false;

/** Tiny hyperscript helper, text is always inserted as text nodes and never as HTML */
export function h<K extends keyof HTMLElementTagNameMap>(
    tag: K,
    props: Record<string, unknown> = {},
    ...children: Child[]
): HTMLElementTagNameMap[K] {
    const el = document.createElement(tag);
    for (const [k, v] of Object.entries(props)) {
        if (v == null || v === false) continue;
        if (k.startsWith('on')) el.addEventListener(k.slice(2).toLowerCase(), v as EventListener);
        else if (k === 'class') el.className = String(v);
        else if (k in el) (el as unknown as Record<string, unknown>)[k] = v;
        else el.setAttribute(k, v === true ? '' : String(v));
    }
    for (const c of children) if (c) el.append(c);
    return el;
}

/** SVG icon drawn by a CSS mask in the current text color, `label` makes it visible to screen readers */
export function icon(url: string, label = ''): HTMLElement {
    const el = h('span', { class: 'icon', role: label ? 'img' : undefined, 'aria-label': label || undefined });
    if (!label) el.setAttribute('aria-hidden', 'true');
    el.style.setProperty('--icon', `url("${url}")`);
    return el;
}

// All times are shown in the 24-hour format whatever the browser locale is
const dayFmt = new Intl.DateTimeFormat('en-GB', { weekday: 'short', day: 'numeric', month: 'short' });
const timeFmt = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });

export const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;

export const fmtDay = (ms: number) => dayFmt.format(ms);
export const fmtTime = (ms: number) => timeFmt.format(ms);

/** "Tue 12 Jan, 14:00–16:00" (minutes since epoch, local time zone) */
export function fmtSlot(start: number, dur: number): string {
    return `${fmtDay(start * 60000)}, ${fmtTime(start * 60000)}–${fmtTime((start + dur) * 60000)}`;
}

export function fmtDur(min: number): string {
    const hh = Math.floor(min / 60);
    const mm = min % 60;
    return [hh ? `${hh} h` : '', mm ? `${mm} min` : ''].filter(Boolean).join(' ') || '0';
}

const pad = (n: number) => String(n).padStart(2, '0');

/** YYYY-MM-DD in local time for <input type="date"> */
export function toDateInput(ms: number): string {
    const d = new Date(ms);
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

/** HH:MM (24 h, local) for text inputs */
export const toTimeInput = (ms: number) => fmtTime(ms);

/**
 * Parses a local date (YYYY-MM-DD) and a 24-hour time ("14:00", "9:30", "1400") into minutes since epoch UTC, rounded down to the 15-minute grid
 *
 * "24:00" means the end of the day
 */
export function parseLocal(date: string, time: string): number | undefined {
    const d = /^(\d{4})-(\d{2})-(\d{2})$/.exec(date.trim());
    const t = /^(\d{1,2}):?(\d{2})$/.exec(time.trim());
    if (!d || !t) return undefined;
    const hh = Number(t[1]);
    const mm = Number(t[2]);
    if (hh > 24 || mm > 59 || (hh === 24 && mm > 0)) return undefined;
    const ms = new Date(Number(d[1]), Number(d[2]) - 1, Number(d[3]), hh, mm).getTime();
    return Number.isNaN(ms) ? undefined : Math.floor(ms / 60000 / 15) * 15;
}

export async function shareOrCopy(url: string, title: string): Promise<string> {
    if (navigator.share) {
        try {
            await navigator.share({ title, url });
            return 'Shared';
        } catch (e) {
            if ((e as Error).name === 'AbortError') return '';
        }
    }
    try {
        await navigator.clipboard.writeText(url);
        return 'Link copied';
    } catch {
        window.prompt('Copy the link', url);
        return '';
    }
}
