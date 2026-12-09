import { describe, expect, it } from 'vitest';

import { coverImage, coverSvg } from './cover';

describe('week identicon cover', () => {
    it('is deterministic for a seed', () => {
        expect(coverSvg('0123456789abcdef')).toBe(coverSvg('0123456789abcdef'));
    });

    it('differs between seeds', () => {
        const covers = new Set(Array.from({ length: 50 }, (_, i) => coverSvg(i.toString(16).padStart(16, '0'))));
        expect(covers.size).toBe(50);
    });

    it('mirrors the week around the middle day', () => {
        const xs = [
            ...coverSvg('ffffffffffffffff').matchAll(
                /<rect x="([\d.]+)" y="([\d.]+)" width="[\d.]+" height="([\d.]+)" rx/g,
            ),
        ]
            .slice(1)
            .map(([, x, y, hgt]) => ({ x: Number(x), key: `${y}:${hgt}` }));
        const byDay = (x: number) =>
            xs
                .filter((b) => b.x === x)
                .map((b) => b.key)
                .sort()
                .join();
        const days = [...new Set(xs.map((b) => b.x))].sort((a, b) => a - b);
        expect(days).toHaveLength(7);
        for (let i = 0; i < 3; i++) expect(byDay(days[i])).toBe(byDay(days[6 - i]));
    });

    it('is a data URL usable as a CSS background', () => {
        expect(coverImage('x')).toMatch(/^url\("data:image\/svg\+xml,%3Csvg[^"]*"\)$/);
    });
});
