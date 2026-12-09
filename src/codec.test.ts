import { describe, expect, it } from 'vitest';

import { decodeLinkValue, encodeLink } from './codec';
import type { Link } from './model';
import { hm, k } from './testing';

describe('link codec', () => {
    const roundTrip = (link: Link) => {
        const enc = encodeLink(link);
        expect(enc.startsWith('m=')).toBe(true);
        return { enc, back: decodeLinkValue(enc.slice(2)) };
    };

    it('invite', () => {
        const link: Link = {
            kind: 'invite',
            id: '0123456789abcdef',
            title: 'Project sync',
            agenda: 'We will discuss the release and plans. '.repeat(10),
            dmin: 2,
            dmax: 8,
            slots: { [k(hm(14), hm(16))]: { yes: 3, maybe: 1 }, [k(hm(10), hm(11))]: { yes: 0, maybe: 2 } },
            best: { [k(hm(14, 30), hm(15, 30))]: { yes: 3, maybe: 0 } },
        };
        const { back } = roundTrip(link);
        expect(back).toEqual(link);
    });

    it('invite without agenda', () => {
        const link: Link = {
            kind: 'invite',
            id: 'ffffffffffffffff',
            title: 'x',
            dmin: 1,
            dmax: 4,
            slots: {},
            best: {},
        };
        const { back } = roundTrip(link);
        expect(back).toEqual({ ...link, agenda: undefined });
    });

    it('reply', () => {
        const link: Link = {
            kind: 'reply',
            id: '0000000000000001',
            ts: 1_800_000_000,
            nick: 'Bob',
            free: { [k(hm(14), hm(15))]: 'yes', [k(hm(16), hm(17))]: 'maybe' },
        };
        const { back } = roundTrip(link);
        expect(back).toEqual(link);
    });

    it('final', () => {
        const link: Link = { kind: 'final', id: '00000000000000aa', title: 'Result', slot: { start: hm(15), dur: 30 } };
        expect(roundTrip(link).back).toEqual(link);
    });

    it('links are plain base64url', () => {
        const link: Link = {
            kind: 'reply',
            id: '0000000000000001',
            ts: 1_800_000_000,
            nick: 'Bob',
            free: { [k(hm(14), hm(15))]: 'yes' },
        };
        expect(encodeLink(link)).toMatch(/^m=[A-Za-z0-9_-]+$/);
    });

    it('garbage is rejected', () => {
        expect(() => decodeLinkValue('AAAA')).toThrow();
        expect(() => decodeLinkValue('!!')).toThrow();
    });
});
