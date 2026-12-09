import { describe, expect, it } from 'vitest';

import { cellsToMarks, marksToCells, paintRange, uniformMark } from './cells';
import { hm, k } from './testing';

describe('grid cells', () => {
    it('round-trips slots through cells and merges adjacent runs', () => {
        const marks = {
            [k(hm(10), hm(11))]: 'yes',
            [k(hm(11), hm(12))]: 'yes',
            [k(hm(14), hm(14, 30))]: 'maybe',
        } as const;
        const cells = marksToCells(marks);
        expect(cells.size).toBe(8 + 2);
        expect(cellsToMarks(cells)).toEqual({ [k(hm(10), hm(12))]: 'yes', [k(hm(14), hm(14, 30))]: 'maybe' });
    });

    it('splits runs on a mark change and paints/erases ranges in any direction', () => {
        const cells = marksToCells({});
        paintRange(cells, hm(11) / 15, hm(10) / 15, 'yes');
        paintRange(cells, hm(10, 30) / 15, hm(10, 45) / 15, 'maybe');
        expect(cellsToMarks(cells)).toEqual({
            [k(hm(10), hm(10, 30))]: 'yes',
            [k(hm(10, 30), hm(11))]: 'maybe',
            [k(hm(11), hm(11, 15))]: 'yes',
        });
        paintRange(cells, hm(10) / 15, hm(11) / 15, 'erase');
        expect(cells.size).toBe(0);
    });

    it('uniformMark reports a shared mark only', () => {
        const cells = marksToCells({ [k(hm(10), hm(11))]: 'yes' });
        expect(uniformMark(cells, hm(10), 60)).toBe('yes');
        expect(uniformMark(cells, hm(10), 120)).toBeUndefined();
        paintRange(cells, hm(10, 30) / 15, hm(10, 30) / 15, 'maybe');
        expect(uniformMark(cells, hm(10), 60)).toBeUndefined();
    });
});
