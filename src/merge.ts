import { normNick } from './model';
import type { Mark, Meeting, ReplyLink, SlotKey } from './model';

export type MergeResult = 'added' | 'same' | 'replaced' | 'stale' | 'foreign';

const sameMarks = (a: Record<SlotKey, Mark>, b: Record<SlotKey, Mark>) => {
    const ka = Object.keys(a);
    return ka.length === Object.keys(b).length && ka.every((k) => a[k] === b[k]);
};

/** Merges Bob's reply into the organizer's database and mutates `m`, the order of replies does not affect the result */
export function mergeReply(m: Meeting, reply: ReplyLink): MergeResult {
    if (reply.id !== m.id) return 'foreign';
    const key = normNick(reply.nick);
    if (!key) return 'foreign';
    const prev = m.responses[key];
    let result: MergeResult;
    if (!prev) {
        m.responses[key] = { nick: reply.nick.trim(), ts: reply.ts, marks: { ...reply.free } };
        result = 'added';
    } else if (sameMarks(prev.marks, reply.free)) {
        return 'same';
    } else if (reply.ts > prev.ts) {
        m.responses[key] = {
            nick: reply.nick.trim(),
            ts: reply.ts,
            marks: { ...reply.free },
            changed: true,
            prev: { ts: prev.ts, marks: prev.marks },
        };
        result = 'replaced';
    } else {
        return 'stale';
    }
    for (const slot of Object.keys(reply.free)) if (!m.slots.includes(slot)) m.slots.push(slot);
    return result;
}

export function rollback(m: Meeting, nick: string): void {
    const r = m.responses[nick];
    if (!r?.prev) return;
    m.responses[nick] = { nick: r.nick, ts: r.prev.ts, marks: r.prev.marks };
}

export function removeSlot(m: Meeting, slot: SlotKey): void {
    m.slots = m.slots.filter((s) => s !== slot);
    for (const r of Object.values(m.responses)) delete r.marks[slot];
}

/** Keeps only slots that at least one participant has marked */
export function recomputeSlots(m: Meeting): void {
    const used = new Set(Object.values(m.responses).flatMap((r) => Object.keys(r.marks)));
    m.slots = m.slots.filter((s) => used.has(s));
    for (const s of used) if (!m.slots.includes(s)) m.slots.push(s);
}
