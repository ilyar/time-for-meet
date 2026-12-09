import { describe, expect, it } from 'vitest';

import { meetingCandidates, tallies } from './candidates';
import { mergeReply, removeSlot, rollback } from './merge';
import type { Meeting, ReplyLink } from './model';
import { hm, k } from './testing';

describe('merging', () => {
    const base = (): Meeting => ({
        id: '0000000000000001',
        title: 't',
        dmin: 2,
        dmax: 4,
        slots: [k(hm(10), hm(12))],
        responses: { alice: { nick: 'Alice', ts: 1, marks: { [k(hm(10), hm(12))]: 'yes' } } },
        owner: 'alice',
    });
    const reply = (nick: string, ts: number, free: ReplyLink['free']) => ({ id: '0000000000000001', ts, nick, free });

    it('new nick, duplicate, newer, older, rollback', () => {
        const m = base();
        const s = k(hm(10), hm(11));
        expect(mergeReply(m, reply(' @Bob ', 10, { [s]: 'yes' }))).toBe('added');
        expect(mergeReply(m, reply('bob', 10, { [s]: 'yes' }))).toBe('same');
        expect(mergeReply(m, reply('BOB', 20, { [s]: 'maybe' }))).toBe('replaced');
        expect(m.responses.bob.changed).toBe(true);
        expect(mergeReply(m, reply('bob', 15, { [s]: 'yes' }))).toBe('stale');
        expect(m.responses.bob.marks[s]).toBe('maybe');
        rollback(m, 'bob');
        expect(m.responses.bob.marks[s]).toBe('yes');
        expect(mergeReply(m, { ...reply('x', 1, {}), id: 'ffffffffffffffff' })).toBe('foreign');
    });

    it('a new slot from Bob joins the shared list and the tallies', () => {
        const m = base();
        const s = k(hm(18), hm(19));
        mergeReply(m, reply('bob', 5, { [s]: 'maybe' }));
        expect(m.slots).toContain(s);
        expect(tallies(m)[s]).toEqual({ yes: 0, maybe: 1 });
        expect(meetingCandidates(m).length).toBeGreaterThan(0);
        removeSlot(m, s);
        expect(m.slots).not.toContain(s);
        expect(m.responses.bob.marks[s]).toBeUndefined();
    });
});
