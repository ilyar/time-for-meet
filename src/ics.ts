const pad = (n: number) => String(n).padStart(2, '0');
const stamp = (ms: number) => {
    const d = new Date(ms);
    return `${d.getUTCFullYear()}${pad(d.getUTCMonth() + 1)}${pad(d.getUTCDate())}T${pad(d.getUTCHours())}${pad(d.getUTCMinutes())}00Z`;
};
const esc = (s: string) => s.replace(/[;,]/g, (c) => '\\' + c).replace(/\r?\n/g, '\\n');

export function buildIcs(id: string, title: string, start: number, dur: number): string {
    return [
        'BEGIN:VCALENDAR',
        'VERSION:2.0',
        'PRODID:-//time-for-meet//EN',
        'BEGIN:VEVENT',
        `UID:${id}@time-for-meet`,
        `DTSTAMP:${stamp(Date.now())}`,
        `DTSTART:${stamp(start * 60000)}`,
        `DTEND:${stamp((start + dur) * 60000)}`,
        `SUMMARY:${esc(title)}`,
        'END:VEVENT',
        'END:VCALENDAR',
        '',
    ].join('\r\n');
}
