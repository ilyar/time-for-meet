import { describe, expect, it } from 'vitest';

import { findCandidates } from './candidates';
import { hm, k } from './testing';

describe('candidates', () => {
    it('example from the design doc', () => {
        const res = findCandidates(
            [
                { nick: 'alice', marks: { [k(hm(14), hm(16))]: 'yes' } },
                { nick: 'bob1', marks: { [k(hm(14, 30), hm(15, 30))]: 'yes' } },
                { nick: 'bob2', marks: { [k(hm(15), hm(16))]: 'maybe' } },
            ],
            2,
            4,
        );
        expect(res[0]).toMatchObject({ start: hm(15), dur: 30, yes: 2, maybe: 1 });
        expect(res[1]).toMatchObject({ start: hm(14, 30), dur: 60, yes: 2, maybe: 0 });
    });

    it('a missing cell excludes the participant', () => {
        const res = findCandidates(
            [
                { nick: 'a', marks: { [k(hm(10), hm(11))]: 'yes' } },
                { nick: 'b', marks: { [k(hm(10), hm(10, 30))]: 'yes' } },
            ],
            4,
            4,
        );
        expect(res).toHaveLength(1);
        expect(res[0]).toMatchObject({ yes: 1, dur: 60 });
    });

    it('overlapping slots of one person count as yes', () => {
        const res = findCandidates(
            [{ nick: 'a', marks: { [k(hm(10), hm(11))]: 'yes', [k(hm(10, 30), hm(11, 30))]: 'maybe' } }],
            4,
            6,
        );
        expect(res[0]).toMatchObject({ yes: 1, dur: 60 });
    });
});
