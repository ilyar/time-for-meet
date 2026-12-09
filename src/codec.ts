import { Cell, Dictionary } from '@ton/core';

import { decodeLinkCell, encodeLinkCell } from './schema/meet';
import type * as Tlb from './schema/meet.d';
import { decodeContainer, encodeContainer } from './transport';
import type { Link, Mark, SlotKey, Tally } from './model';

const idToBig = (id: string) => BigInt('0x' + id);
const bigToId = (n: bigint) => n.toString(16).padStart(16, '0');

/** Dictionary with 48-bit slot keys, values are serialized by the TLB runtime */
function toDict<T, V>(map: Record<SlotKey, T>, value: (t: T) => V): Dictionary<bigint, V> {
    const d = Dictionary.empty<bigint, V>(Dictionary.Keys.BigUint(48));
    for (const [k, t] of Object.entries(map)) d.set(BigInt(k), value(t));
    return d;
}

function fromDict<V, T>(d: Dictionary<bigint, V>, value: (v: V) => T): Record<SlotKey, T> {
    return Object.fromEntries(d.keys().map((k) => [k.toString(), value(d.get(k) as V)]));
}

const tallyOut = (t: Tally): Tlb.Tally => ({ kind: 'Tally', yes: Math.min(255, t.yes), maybe: Math.min(255, t.maybe) });
const tallyIn = (t: Tlb.Tally): Tally => ({ yes: t.yes, maybe: t.maybe });
const markOut = (m: Mark): Tlb.Mark => ({ kind: m === 'yes' ? 'Mark_mark_yes' : 'Mark_mark_maybe' });
const markIn = (m: Tlb.Mark): Mark => (m.kind === 'Mark_mark_yes' ? 'yes' : 'maybe');

export function toTlbValue(link: Link): Tlb.Link {
    switch (link.kind) {
        case 'invite':
            return {
                kind: 'Link_invite',
                id: idToBig(link.id),
                title: link.title,
                has_agenda: link.agenda ? 1 : 0,
                agenda: link.agenda || undefined,
                dmin: link.dmin,
                dmax: link.dmax,
                slots: toDict(link.slots, tallyOut),
                best: toDict(link.best, tallyOut),
            };
        case 'reply':
            return {
                kind: 'Link_reply',
                id: idToBig(link.id),
                ts: link.ts,
                nick: link.nick,
                free: toDict(link.free, markOut),
            };
        case 'final':
            return {
                kind: 'Link_final',
                id: idToBig(link.id),
                title: link.title,
                start: link.slot.start,
                dur: link.slot.dur,
            };
    }
}

export function fromTlbValue(v: Tlb.Link): Link {
    switch (v.kind) {
        case 'Link_invite':
            return {
                kind: 'invite',
                id: bigToId(v.id),
                title: v.title,
                agenda: v.has_agenda ? v.agenda : undefined,
                dmin: v.dmin,
                dmax: v.dmax,
                slots: fromDict(v.slots, tallyIn),
                best: fromDict(v.best, tallyIn),
            };
        case 'Link_reply':
            return { kind: 'reply', id: bigToId(v.id), ts: v.ts, nick: v.nick, free: fromDict(v.free, markIn) };
        case 'Link_final':
            return { kind: 'final', id: bigToId(v.id), title: v.title, slot: { start: v.start, dur: v.dur } };
        default:
            throw new Error('Unknown link kind: ' + (v as { kind: string }).kind);
    }
}

/** Link to the value of `#m=` */
export function encodeLink(link: Link): string {
    const bytes = encodeLinkCell(toTlbValue(link)).toBoc({ idx: false, crc32: false });
    return 'm=' + encodeContainer(bytes);
}

export function decodeLinkValue(value: string): Link {
    const bytes = decodeContainer(value);
    return fromTlbValue(decodeLinkCell(Cell.fromBoc(Buffer.from(bytes))[0]));
}

/** Extracts every `#m=...` link from arbitrary text or a bare parameter */
export function decodeLinksFromText(text: string): Link[] {
    const values = [...text.matchAll(/[#&?]?m=([A-Za-z0-9_-]+)/g)].map((m) => m[1]);
    const out: Link[] = [];
    for (const v of values) {
        try {
            out.push(decodeLinkValue(v));
        } catch {
            // skip anything that does not decode
        }
    }
    return out;
}
