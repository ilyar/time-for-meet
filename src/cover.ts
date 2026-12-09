// Week identicon: a deterministic cover picture for an event, drawn from its id
//
// The picture is a seven-day week, as in the time map: every day column holds one or two busy blocks, the columns are
// mirrored around Thursday like a classic identicon, and a light band across the week marks the meeting time

const W = 160;
const H = 100;
const DAYS = 7;
const STEPS = 8; // time steps per column
const PAD_X = 14;
const PAD_Y = 12;

/** FNV-1a, 32 bits */
function fnv1a(text: string): number {
    let h = 0x811c9dc5;
    for (let i = 0; i < text.length; i++) {
        h ^= text.charCodeAt(i);
        h = Math.imul(h, 0x01000193);
    }
    return h >>> 0;
}

/** mulberry32, a small seeded generator of numbers in [0, 1) */
function random(seed: number): () => number {
    let a = seed;
    return () => {
        a = (a + 0x6d2b79f5) | 0;
        let t = Math.imul(a ^ (a >>> 15), 1 | a);
        t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
        return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
    };
}

interface Block {
    start: number;
    len: number;
}

/** One or two non-overlapping busy blocks of a day column */
function dayBlocks(next: () => number): Block[] {
    const first: Block = { start: Math.floor(next() * (STEPS - 1)), len: 1 + Math.floor(next() * 3) };
    first.len = Math.min(first.len, STEPS - first.start);
    const blocks = [first];
    const after = first.start + first.len + 1;
    if (after < STEPS && next() < 0.6) {
        const start = after + Math.floor(next() * (STEPS - after));
        blocks.push({ start, len: Math.min(1 + Math.floor(next() * 2), STEPS - start) });
    }
    return blocks;
}

const r1 = (n: number) => Math.round(n * 10) / 10;

/** SVG source of the cover for `seed`, the same seed always gives the same picture */
export function coverSvg(seed: string): string {
    const next = random(fnv1a(seed));
    const hue = Math.floor(next() * 360);
    const hue2 = (hue + 30 + Math.floor(next() * 60)) % 360;
    const angle = Math.floor(next() * 4) * 45;

    const half = Math.ceil(DAYS / 2);
    const left = Array.from({ length: half }, () => dayBlocks(next));
    const week = [...left, ...left.slice(0, DAYS - half).reverse()];

    const colW = (W - 2 * PAD_X) / DAYS;
    const stepH = (H - 2 * PAD_Y) / STEPS;
    const barW = colW * 0.62;
    const meet = Math.floor(next() * STEPS);

    const parts: string[] = [
        `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${W} ${H}" preserveAspectRatio="xMidYMid slice">`,
        `<defs><linearGradient id="g" gradientTransform="rotate(${angle} .5 .5)">`,
        `<stop offset="0" stop-color="hsl(${hue} 85% 62%)"/><stop offset="1" stop-color="hsl(${hue2} 85% 66%)"/>`,
        `</linearGradient></defs>`,
        `<rect width="${W}" height="${H}" fill="url(#g)"/>`,
        `<rect x="${PAD_X / 2}" y="${r1(PAD_Y + meet * stepH)}" width="${W - PAD_X}" height="${r1(stepH)}" rx="${r1(stepH / 2)}" fill="#fff" fill-opacity=".22"/>`,
    ];
    week.forEach((blocks, day) => {
        const x = r1(PAD_X + day * colW + (colW - barW) / 2);
        for (const b of blocks) {
            const opacity = r1(0.45 + (0.4 * ((b.start + day) % 3)) / 2);
            parts.push(
                `<rect x="${x}" y="${r1(PAD_Y + b.start * stepH + 1)}" width="${r1(barW)}" height="${r1(b.len * stepH - 2)}" rx="${r1(barW / 3)}" fill="#fff" fill-opacity="${opacity}"/>`,
            );
        }
    });
    parts.push('</svg>');
    return parts.join('');
}

/** CSS `background-image` value with the cover for `seed` */
export function coverImage(seed: string): string {
    return `url("data:image/svg+xml,${encodeURIComponent(coverSvg(seed))}")`;
}
