import { STEP, slotFromKey, slotKey } from './model';
import type { Candidate, Mark, Meeting, SlotKey, Tally } from './model';

export interface Detailed extends Candidate {
    yesNicks: string[];
    maybeNicks: string[];
}

/** For one participant: cell in 15-minute steps to the best mark */
function cellMarks(marks: Record<SlotKey, Mark>): Map<number, Mark> {
    const cells = new Map<number, Mark>();
    for (const [key, mark] of Object.entries(marks)) {
        const { start, dur } = slotFromKey(key);
        for (let c = start / STEP; c < (start + dur) / STEP; c++) {
            if (cells.get(c) !== 'yes') cells.set(c, mark);
        }
    }
    return cells;
}

/**
 * Candidates on the intersections of the 15-minute grid, with a length from `dmin` to `dmax` steps
 *
 * A participant is "yes" if every cell is "yes" and "maybe" if every cell is at least "maybe"
 *
 * Among overlapping candidates with the same participants only the longest stays, the earliest on a tie
 */
export function findCandidates(
    people: { nick: string; marks: Record<SlotKey, Mark> }[],
    dmin: number,
    dmax: number,
): Detailed[] {
    const grids = people.map((p) => ({ nick: p.nick, cells: cellMarks(p.marks) }));
    const all = new Set<number>();
    for (const g of grids) for (const c of g.cells.keys()) all.add(c);
    const found: Detailed[] = [];
    for (const first of all) {
        for (let len = Math.max(1, dmin); len <= dmax; len++) {
            const yesNicks: string[] = [];
            const maybeNicks: string[] = [];
            for (const g of grids) {
                let yes = true;
                let any = true;
                for (let c = first; c < first + len; c++) {
                    const m = g.cells.get(c);
                    if (!m) {
                        any = false;
                        break;
                    }
                    if (m !== 'yes') yes = false;
                }
                if (!any) continue;
                (yes ? yesNicks : maybeNicks).push(g.nick);
            }
            if (yesNicks.length + maybeNicks.length === 0) break; // longer runs cannot be covered either
            found.push({
                start: first * STEP,
                dur: len * STEP,
                yes: yesNicks.length,
                maybe: maybeNicks.length,
                yesNicks,
                maybeNicks,
            });
        }
    }
    const same = (a: Detailed, b: Detailed) =>
        a.yes === b.yes &&
        a.maybe === b.maybe &&
        a.yesNicks.join('\0') === b.yesNicks.join('\0') &&
        a.maybeNicks.join('\0') === b.maybeNicks.join('\0');
    const overlaps = (a: Detailed, b: Detailed) => a.start < b.start + b.dur && b.start < a.start + a.dur;
    const kept = found.filter(
        (a) =>
            !found.some(
                (b) =>
                    b !== a &&
                    same(a, b) &&
                    overlaps(a, b) &&
                    (b.dur > a.dur || (b.dur === a.dur && b.start < a.start)),
            ),
    );
    return kept.sort((a, b) => b.yes - a.yes || b.maybe - a.maybe || b.dur - a.dur || a.start - b.start);
}

export function meetingCandidates(m: Meeting): Detailed[] {
    return findCandidates(Object.values(m.responses), m.dmin, m.dmax);
}

export function tallies(m: Meeting): Record<SlotKey, Tally> {
    const out: Record<SlotKey, Tally> = {};
    for (const key of m.slots) out[key] = { yes: 0, maybe: 0 };
    for (const r of Object.values(m.responses)) {
        for (const [key, mark] of Object.entries(r.marks)) {
            const t = out[key];
            if (!t) continue;
            if (mark === 'yes') t.yes++;
            else t.maybe++;
        }
    }
    return out;
}

export const candidateKey = (c: Candidate): SlotKey => slotKey(c);
