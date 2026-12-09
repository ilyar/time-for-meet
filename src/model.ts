export const STEP = 15; // minutes
export type Mark = 'yes' | 'maybe';

/** A slot: start in minutes since epoch (UTC) and duration in minutes */
export interface Slot {
    start: number;
    dur: number;
}

export type SlotKey = string; // decimal form of the bigint key
export const slotKey = (s: Slot): SlotKey => (BigInt(s.start) * 65536n + BigInt(s.dur)).toString();
export function slotFromKey(key: SlotKey): Slot {
    const v = BigInt(key);
    return { start: Number(v >> 16n), dur: Number(v & 0xffffn) };
}

export interface Tally {
    yes: number;
    maybe: number;
}

export interface Candidate extends Slot {
    yes: number;
    maybe: number;
}

export interface Response {
    nick: string;
    ts: number; // seconds
    marks: Record<SlotKey, Mark>;
    changed?: boolean;
    prev?: { ts: number; marks: Record<SlotKey, Mark> };
}

/** An event in the organizer's database in `localStorage` */
export interface Meeting {
    id: string; // hex, 16 characters
    title: string;
    agenda?: string;
    dmin: number; // in 15-minute steps
    dmax: number;
    slots: SlotKey[];
    responses: Record<string, Response>; // key: normalized nick
    owner: string; // normalized nick of the organizer
}

/** The invitation as the next Bob sees it */
export interface Invite {
    id: string;
    title: string;
    agenda?: string;
    dmin: number;
    dmax: number;
    slots: Record<SlotKey, Tally>;
    best: Record<SlotKey, Tally>;
}

export interface ReplyLink {
    id: string;
    ts: number;
    nick: string;
    free: Record<SlotKey, Mark>;
}

export interface FinalLink {
    id: string;
    title: string;
    slot: Slot;
}

export type Link = ({ kind: 'invite' } & Invite) | ({ kind: 'reply' } & ReplyLink) | ({ kind: 'final' } & FinalLink);

export function normNick(nick: string): string {
    return nick.trim().replace(/^@+/, '').trim().toLowerCase();
}
