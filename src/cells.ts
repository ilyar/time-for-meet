import { STEP, slotFromKey, slotKey } from './model';
import type { Mark, SlotKey } from './model';

/** Availability on the 15-minute grid: cell index (minutes since epoch UTC / 15) to mark */
export type Cells = Map<number, Mark>;
export type Brush = Mark | 'erase';

/** Expands slots into grid cells, "yes" wins over "maybe" where slots overlap */
export function marksToCells(marks: Record<SlotKey, Mark>): Cells {
    const cells: Cells = new Map();
    for (const [key, mark] of Object.entries(marks)) {
        const { start, dur } = slotFromKey(key);
        for (let c = start / STEP; c < (start + dur) / STEP; c++) {
            if (cells.get(c) !== 'yes') cells.set(c, mark);
        }
    }
    return cells;
}

/** Collapses cells into slots, each run of adjacent cells with the same mark becomes one slot */
export function cellsToMarks(cells: Cells): Record<SlotKey, Mark> {
    const out: Record<SlotKey, Mark> = {};
    const sorted = [...cells.keys()].sort((a, b) => a - b);
    let i = 0;
    while (i < sorted.length) {
        const mark = cells.get(sorted[i])!;
        let j = i;
        while (j + 1 < sorted.length && sorted[j + 1] === sorted[j] + 1 && cells.get(sorted[j + 1]) === mark) j++;
        out[slotKey({ start: sorted[i] * STEP, dur: (j - i + 1) * STEP })] = mark;
        i = j + 1;
    }
    return out;
}

/** Applies a brush to every cell from `a` to `b` inclusive, in any order */
export function paintRange(cells: Cells, a: number, b: number, brush: Brush): void {
    for (let c = Math.min(a, b); c <= Math.max(a, b); c++) {
        if (brush === 'erase') cells.delete(c);
        else cells.set(c, brush);
    }
}

/** Mark shared by every cell of the slot, or undefined when it is empty or mixed */
export function uniformMark(cells: Cells, start: number, dur: number): Mark | undefined {
    let found: Mark | undefined;
    for (let c = start / STEP; c < (start + dur) / STEP; c++) {
        const m = cells.get(c);
        if (!m || (found && m !== found)) return undefined;
        found = m;
    }
    return found;
}
