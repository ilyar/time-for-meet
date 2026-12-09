import { STEP, slotFromKey } from '../model';
import type { Mark } from '../model';
import { cellsToMarks, paintRange } from '../cells';
import type { Cells } from '../cells';
import { fmtSlot, h, parseLocal, toDateInput } from './dom';
import { localMidnight, weekGrid } from './grid';

export interface EditorOptions {
    cells: Cells;
    onChange: () => void;
    shared?: Map<number, { yes: number; maybe: number }>;
}

/**
 * Availability editor: the seven-day grid, exact time entry in the 24-hour format and the list of selected ranges, all of them edit the same `cells` map
 */
export function availabilityEditor(opts: EditorOptions): { el: HTMLElement; refresh: () => void } {
    const earliest = [...opts.cells.keys(), ...(opts.shared?.keys() ?? [])].sort((a, b) => a - b)[0];
    const nowMin = Date.now() / 60000;
    const firstDay = localMidnight(
        (earliest !== undefined && earliest * STEP > nowMin - 1440 ? earliest * STEP : nowMin) * 60000,
    );

    const selected = h('ul', { class: 'selected' });
    const grid = weekGrid({
        cells: opts.cells,
        shared: opts.shared,
        firstDay,
        onChange: () => {
            renderSelected();
            opts.onChange();
        },
    });

    function changed() {
        grid.refresh();
        renderSelected();
        opts.onChange();
    }

    function renderSelected() {
        const entries = Object.entries(cellsToMarks(opts.cells)).sort(
            (a, b) => slotFromKey(a[0]).start - slotFromKey(b[0]).start,
        );
        selected.replaceChildren(
            ...(entries.length
                ? entries.map(([key, mark]) => {
                      const s = slotFromKey(key);
                      const from = s.start / STEP;
                      const to = (s.start + s.dur) / STEP - 1;
                      return h(
                          'li',
                          {},
                          h('span', { class: 'chip chip-' + mark }, mark === 'yes' ? 'Yes' : 'Maybe'),
                          ' ' + fmtSlot(s.start, s.dur),
                          h(
                              'button',
                              {
                                  type: 'button',
                                  class: 'link',
                                  onclick: () => {
                                      paintRange(opts.cells, from, to, mark === 'yes' ? 'maybe' : 'yes');
                                      changed();
                                  },
                              },
                              mark === 'yes' ? 'make maybe' : 'make yes',
                          ),
                          h(
                              'button',
                              {
                                  type: 'button',
                                  class: 'link',
                                  onclick: () => {
                                      paintRange(opts.cells, from, to, 'erase');
                                      changed();
                                  },
                              },
                              'remove',
                          ),
                      );
                  })
                : [h('li', { class: 'hint' }, 'Nothing selected yet')]),
        );
    }

    // Exact time entry in the 24-hour format
    const dayDefault = new Date(firstDay + 24 * 3_600_000 + 12 * 3_600_000);
    const date = h('input', { type: 'date', value: toDateInput(dayDefault.getTime()), 'aria-label': 'Date' });
    const from = h('input', {
        type: 'text',
        value: '14:00',
        inputMode: 'numeric',
        maxLength: 5,
        placeholder: 'HH:MM',
        'aria-label': 'From (24 h)',
        class: 'time',
    });
    const to = h('input', {
        type: 'text',
        value: '16:00',
        inputMode: 'numeric',
        maxLength: 5,
        placeholder: 'HH:MM',
        'aria-label': 'To (24 h)',
        class: 'time',
    });
    const mark = h(
        'select',
        { 'aria-label': 'Mark' },
        h('option', { value: 'yes' }, 'Yes'),
        h('option', { value: 'maybe' }, 'Maybe'),
    );
    const err = h('span', { class: 'err' });
    const exact = h(
        'div',
        { class: 'adder' },
        h('label', {}, 'Date', date),
        h('label', {}, 'From (24 h)', from),
        h('label', {}, 'To (24 h)', to),
        h('label', {}, 'Mark', mark),
        h(
            'button',
            {
                type: 'button',
                onclick: () => {
                    const s = parseLocal(date.value, from.value);
                    const e = parseLocal(date.value, to.value);
                    if (s === undefined || e === undefined)
                        return void (err.textContent = 'Use the 24-hour format, e.g. 14:30');
                    if (e <= s) return void (err.textContent = 'The end must be after the start');
                    err.textContent = '';
                    paintRange(opts.cells, s / STEP, e / STEP - 1, mark.value as Mark);
                    changed();
                },
            },
            'Add exact time',
        ),
        err,
    );

    renderSelected();
    const el = h(
        'div',
        { class: 'editor' },
        grid.el,
        h('h3', {}, 'Exact time'),
        exact,
        h('h3', {}, 'Your selected times'),
        selected,
    );
    return { el, refresh: changed };
}
