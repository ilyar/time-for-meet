import { describe, expect, it } from 'vitest';

import { parseLocal } from './dom';

describe('24-hour time parsing', () => {
    it('parses local date and time, snapping to 15 minutes', () => {
        const a = parseLocal('2027-01-12', '14:00')!;
        expect(parseLocal('2027-01-12', '1400')).toBe(a);
        expect(parseLocal('2027-01-12', '14:07')).toBe(a);
        expect(parseLocal('2027-01-12', '14:20')).toBe(a + 15);
        expect(parseLocal('2027-01-12', '24:00')).toBe(parseLocal('2027-01-13', '00:00'));
        expect(parseLocal('2027-01-12', '25:00')).toBeUndefined();
        expect(parseLocal('2027-01-12', '2:00 PM')).toBeUndefined();
        expect(parseLocal('nope', '14:00')).toBeUndefined();
    });
});
