// Generates time_for_meet_bot/testdata/fixtures/candidates.json from the v1 TypeScript engine (the reference implementation).
// Run: bun script/gen-fixtures.ts
import { writeFileSync } from 'node:fs';

import { findCandidates } from '../src/candidates';
import { STEP, slotKey } from '../src/model';
import type { Mark } from '../src/model';

interface Slot {
    start: number;
    dur: number;
    mark: Mark;
}
interface Case {
    name: string;
    dmin: number;
    dmax: number;
    people: { name: string; slots: Slot[] }[];
}

// mulberry32: a deterministic PRNG, so the file is reproducible
function rng(seed: number): () => number {
    return () => {
        seed = (seed + 0x6d2b79f5) | 0;
        let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
        t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
        return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
    };
}

const base = 28_000_000 * 15; // minutes since epoch, a multiple of 15
const cases: Case[] = [
    { name: 'empty', dmin: 2, dmax: 4, people: [] },
    { name: 'no marks', dmin: 2, dmax: 4, people: [{ name: 'a', slots: [] }] },
    {
        name: 'design example',
        dmin: 2,
        dmax: 4,
        people: [
            { name: 'alice', slots: [{ start: base + 120, dur: 120, mark: 'yes' }] },
            { name: 'bob1', slots: [{ start: base + 150, dur: 60, mark: 'yes' }] },
            { name: 'bob2', slots: [{ start: base + 180, dur: 60, mark: 'maybe' }] },
        ],
    },
    {
        name: 'only maybe',
        dmin: 4,
        dmax: 4,
        people: [
            { name: 'a', slots: [{ start: base, dur: 60, mark: 'maybe' }] },
            { name: 'b', slots: [{ start: base, dur: 60, mark: 'maybe' }] },
        ],
    },
    {
        name: 'overlap yes wins',
        dmin: 4,
        dmax: 6,
        people: [
            {
                name: 'a',
                slots: [
                    { start: base, dur: 60, mark: 'yes' },
                    { start: base + 30, dur: 60, mark: 'maybe' },
                ],
            },
        ],
    },
];

const r = rng(42);
for (let n = 0; n < 150; n++) {
    const count = 1 + Math.floor(r() * 8);
    const dmin = 1 + Math.floor(r() * 4);
    const dmax = dmin + Math.floor(r() * 5);
    const people: Case['people'] = [];
    for (let i = 0; i < count; i++) {
        const slots: Slot[] = [];
        const k = Math.floor(r() * 5);
        for (let j = 0; j < k; j++) {
            slots.push({
                start: base + Math.floor(r() * 48) * STEP,
                dur: (1 + Math.floor(r() * 8)) * STEP,
                mark: r() < 0.6 ? 'yes' : 'maybe',
            });
        }
        people.push({ name: `p${i}`, slots });
    }
    // v1 keeps marks in a map by slot key, so duplicates of one (start, dur) collapse: last wins
    for (const p of people) {
        const byKey = new Map(p.slots.map((s) => [slotKey(s), s]));
        p.slots = [...byKey.values()];
    }
    cases.push({ name: `random ${n}`, dmin, dmax, people });
}

const out = cases.map((c) => {
    const res = findCandidates(
        c.people.map((p) => ({
            nick: p.name,
            marks: Object.fromEntries(p.slots.map((s) => [slotKey(s), s.mark])),
        })),
        c.dmin,
        c.dmax,
    );
    return {
        ...c,
        expect: res.map((x) => ({
            start: x.start,
            dur: x.dur,
            yes: x.yesNicks,
            maybe: x.maybeNicks,
        })),
    };
});
writeFileSync('time_for_meet_bot/testdata/fixtures/candidates.json', JSON.stringify(out, null, 1) + '\n');
console.log(`${out.length} cases, ${out.filter((c) => c.expect.length).length} non-empty`);
