import { STEP } from '../model';
import { paintRange } from '../cells';
import type { Brush, Cells } from '../cells';
import { fmtDay, fmtTime, h } from './dom';

const ROWS = 96; // 24 h × 4
const ROW_PX = 16;
const DAY_MS = 86_400_000;

export interface GridOptions {
    /** Availability being edited, the grid mutates it in place and calls `onChange` */
    cells: Cells;
    onChange: () => void;
    /** Per-cell tallies of the slots already proposed, shown as a blue shade */
    shared?: Map<number, { yes: number; maybe: number }>;
    /** Local midnight in ms of the first day to show */
    firstDay: number;
}

/** Local midnight of the day containing `ms` */
export function localMidnight(ms: number): number {
    const d = new Date(ms);
    return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
}

/** Cell index of a row (0..95) of the local day starting at `dayStart`, DST-safe */
function cellAt(dayStart: number, row: number): number {
    const d = new Date(dayStart);
    const t = new Date(d.getFullYear(), d.getMonth(), d.getDate(), 0, row * STEP).getTime();
    return Math.floor(t / 60000 / STEP);
}

/**
 * Seven-day time map with 15-minute rows: drag with the mouse to paint a time range with the chosen brush, on touch screens tap the start cell and then the end cell
 */
export function weekGrid(opts: GridOptions): { el: HTMLElement; refresh: () => void } {
    let first = localMidnight(opts.firstDay);
    let brush: Brush = 'yes';
    let anchor: { col: number; row: number } | undefined; // touch: first tap
    let drag: { col: number; row: number; base: Cells } | undefined; // mouse: drag in progress
    const cellEls: { el: HTMLElement; cell: number; col: number; row: number }[] = [];

    const body = h('div', { class: 'grid-body' });
    const head = h('div', { class: 'grid-head' });
    const range = h('span', { class: 'grid-range' });
    const scroller = h('div', { class: 'grid-scroll', style: `height:${ROW_PX * 28}px` }, body);

    const days = () => Array.from({ length: 7 }, (_, i) => first + i * DAY_MS + 12 * 3_600_000); // noon avoids DST edges
    const dayStart = (col: number) => localMidnight(days()[col]);

    function paintCls() {
        for (const { el, cell, col, row } of cellEls) {
            const m = opts.cells.get(cell);
            const t = opts.shared?.get(cell);
            el.className =
                'cell' +
                (m ? ' c-' + m : '') +
                (t ? ' shared' : '') +
                (anchor && anchor.col === col && anchor.row === row ? ' anchor' : '') +
                (row % 4 === 0 ? ' hour' : '');
            el.title = t
                ? `${fmtTime(cell * STEP * 60000)} · yes ${t.yes}, maybe ${t.maybe}`
                : fmtTime(cell * STEP * 60000);
        }
    }

    function build() {
        cellEls.length = 0;
        const ds = days();
        range.textContent = `${fmtDay(ds[0])} – ${fmtDay(ds[6])}`;
        head.replaceChildren(
            h('div', { class: 'time-gutter' }),
            ...ds.map((d) => h('div', { class: 'day-label' }, fmtDay(d))),
        );
        const gutter = h('div', { class: 'time-gutter' });
        for (let r = 0; r < ROWS; r++) {
            gutter.append(
                h(
                    'div',
                    { class: 'tick', style: `height:${ROW_PX}px` },
                    r % 4 === 0 ? fmtTime(cellAt(first, r) * STEP * 60000) : '',
                ),
            );
        }
        const cols = ds.map((d, col) => {
            const ds0 = localMidnight(d);
            const column = h('div', { class: 'day-col', 'data-col': col });
            for (let r = 0; r < ROWS; r++) {
                const el = h('div', { style: `height:${ROW_PX}px` });
                cellEls.push({ el, cell: cellAt(ds0, r), col, row: r });
                column.append(el);
            }
            return column;
        });
        body.replaceChildren(gutter, ...cols);
        paintCls();
    }

    const rowAt = (col: number, clientY: number) => {
        const rect = (body.children[col + 1] as HTMLElement).getBoundingClientRect();
        return Math.max(0, Math.min(ROWS - 1, Math.floor((clientY - rect.top) / ROW_PX)));
    };
    const cellOf = (col: number, row: number) => cellAt(dayStart(col), row);

    body.addEventListener('pointerdown', (e) => {
        const target = (e.target as HTMLElement).closest('.day-col') as HTMLElement | null;
        if (!target) return;
        const col = Number(target.dataset.col);
        const row = rowAt(col, e.clientY);
        if (e.pointerType === 'touch') return; // handled on pointerup as a tap
        e.preventDefault();
        drag = { col, row, base: new Map(opts.cells) };
        paintRange(opts.cells, cellOf(col, row), cellOf(col, row), brush);
        paintCls();
        const move = (ev: PointerEvent) => {
            if (!drag) return;
            opts.cells.clear();
            for (const [k, v] of drag.base) opts.cells.set(k, v);
            paintRange(opts.cells, cellOf(drag.col, drag.row), cellOf(drag.col, rowAt(drag.col, ev.clientY)), brush);
            paintCls();
        };
        const up = () => {
            drag = undefined;
            window.removeEventListener('pointermove', move);
            window.removeEventListener('pointerup', up);
            window.removeEventListener('pointercancel', up);
            paintCls();
            opts.onChange();
        };
        window.addEventListener('pointermove', move);
        window.addEventListener('pointerup', up);
        window.addEventListener('pointercancel', up);
    });

    body.addEventListener('pointerup', (e) => {
        if (e.pointerType !== 'touch') return;
        const target = (e.target as HTMLElement).closest('.day-col') as HTMLElement | null;
        if (!target) return;
        const col = Number(target.dataset.col);
        const row = rowAt(col, e.clientY);
        if (anchor && anchor.col === col) {
            paintRange(opts.cells, cellOf(col, anchor.row), cellOf(col, row), brush);
            anchor = undefined;
            paintCls();
            opts.onChange();
        } else {
            anchor = { col, row };
            paintCls();
        }
    });

    const brushBtn = (b: Brush, label: string) => {
        const btn = h(
            'button',
            {
                type: 'button',
                class: 'brush brush-' + b,
                onclick: () => {
                    brush = b;
                    anchor = undefined;
                    sync();
                    paintCls();
                },
            },
            label,
        );
        return { b, btn };
    };
    const brushes = [brushBtn('yes', 'Yes'), brushBtn('maybe', 'Maybe'), brushBtn('erase', 'Erase')];
    const sync = () => brushes.forEach(({ b, btn }) => btn.classList.toggle('on', b === brush));
    sync();

    const shift = (days: number) => {
        first += days * DAY_MS;
        first = localMidnight(first + 12 * 3_600_000);
        anchor = undefined;
        build();
    };

    const root = h(
        'div',
        { class: 'week-grid' },
        h(
            'div',
            { class: 'grid-bar' },
            h('div', { class: 'brushes' }, ...brushes.map((x) => x.btn)),
            h(
                'div',
                { class: 'week-nav' },
                h('button', { type: 'button', onclick: () => shift(-7) }, '‹'),
                range,
                h('button', { type: 'button', onclick: () => shift(7) }, '›'),
            ),
        ),
        h('p', { class: 'hint' }, 'Drag to select a time range, on touch screens tap the start, then the end'),
        h('div', { class: 'grid-frame' }, head, scroller),
    );
    build();
    // Start the view at the earliest marked or shared time of day, otherwise at 08:00
    const hours = [...opts.cells.keys(), ...(opts.shared?.keys() ?? [])].map((c) =>
        new Date(c * STEP * 60000).getHours(),
    );
    queueMicrotask(() => (scroller.scrollTop = Math.max(0, (hours.length ? Math.min(...hours) - 1 : 8) * 4 * ROW_PX)));
    return { el: root, refresh: paintCls };
}
