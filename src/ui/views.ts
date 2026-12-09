import { coverImage } from '../cover';
import durationIcon from '../icons/duration.svg';
import editIcon from '../icons/edit.svg';
import logoIcon from '../icons/logo.svg';
import timezoneIcon from '../icons/timezone.svg';
import { encodeLink, decodeLinksFromText } from '../codec';
import { findCandidates, meetingCandidates, tallies } from '../candidates';
import { cellsToMarks, marksToCells, paintRange, uniformMark } from '../cells';
import type { Cells } from '../cells';
import { mergeReply, recomputeSlots, removeSlot, rollback } from '../merge';
import { STEP, normNick, slotFromKey, slotKey } from '../model';
import type { FinalLink, Invite, Link, Meeting, ReplyLink } from '../model';
import * as store from '../store';
import { buildIcs } from '../ics';
import { availabilityEditor } from './editor';
import { fmtDay, fmtDur, fmtSlot, fmtTime, h, icon, shareOrCopy, tz } from './dom';

const root = () => document.getElementById('app')!;
const base = () => location.origin + location.pathname;

const toast = (text: string) => {
    if (!text) return;
    const t = h('div', { class: 'toast' }, text);
    document.body.append(t);
    setTimeout(() => t.remove(), 2500);
};
const go = (query: string) => {
    history.replaceState(null, '', base() + query);
    void route();
};
function linkUrl(link: Link): string {
    return base() + '#' + encodeLink(link);
}

/** Page shell: brand bar, a gradient cover and one or two cards */
function page(opts: { left: (Node | null)[]; right?: (Node | null)[]; wide?: boolean }): void {
    const cols = h('div', { class: 'cols' + (opts.right ? '' : ' single') });
    cols.append(h('div', { class: 'col-left' }, ...(opts.left.filter(Boolean) as Node[])));
    if (opts.right) cols.append(h('div', { class: 'col-right' }, ...(opts.right.filter(Boolean) as Node[])));
    root().replaceChildren(
        h('header', { class: 'brand' }, h('a', { href: base() }, icon(logoIcon), 'Time for meet')),
        cols,
        h('footer', {}, 'No server: everything travels in links, anyone with a link can read its data'),
    );
    window.scrollTo(0, 0);
}

const card = (...children: (Node | null)[]) => h('section', { class: 'card' }, ...(children.filter(Boolean) as Node[]));
const dateBadge = (ms: number) =>
    h(
        'div',
        { class: 'date-badge' },
        h('div', { class: 'mon' }, new Intl.DateTimeFormat('en-GB', { month: 'short' }).format(ms)),
        h('div', { class: 'day' }, String(new Date(ms).getDate())),
    );

/** Cover of an event: the week identicon of its id */
function eventCover(id: string): HTMLElement {
    const el = h('div', { class: 'cover' });
    el.style.backgroundImage = coverImage(id);
    return el;
}

function eventHeader(id: string, title: string, agenda: string | undefined, dmin: number, dmax: number): Node[] {
    return [
        eventCover(id),
        h('h1', {}, title),
        agenda ? h('p', { class: 'agenda' }, agenda) : null,
        h(
            'ul',
            { class: 'facts' },
            h('li', {}, icon(durationIcon, 'Duration'), `${fmtDur(dmin * STEP)} – ${fmtDur(dmax * STEP)}`),
            h('li', {}, icon(timezoneIcon, 'Time zone'), `Times shown in ${tz} (24 h)`),
        ),
    ].filter(Boolean) as Node[];
}

// Home: create an event
export function home(notice = ''): void {
    const cells: Cells = new Map();
    const title = h('input', { class: 'title-input', required: true, maxLength: 120, placeholder: 'Event name' });
    const agenda = h('textarea', { rows: 3, maxLength: 600, placeholder: 'Description or agenda (optional)' });
    const nick = h('input', { required: true, maxLength: 40, value: store.getNick(), placeholder: 'Your name' });
    const opts = (sel: number) =>
        Array.from({ length: 32 }, (_, i) =>
            h('option', { value: i + 1, selected: i + 1 === sel }, fmtDur((i + 1) * STEP)),
        );
    const dmin = h('select', {}, ...opts(2));
    const dmax = h('select', {}, ...opts(8));
    const err = h('p', { class: 'err' });
    const editor = availabilityEditor({ cells, onChange: () => {} });

    const create = () => {
        const a = Number(dmin.value);
        const b = Number(dmax.value);
        const marks = cellsToMarks(cells);
        if (!title.value.trim()) return void (err.textContent = 'Give the event a name');
        if (!normNick(nick.value)) return void (err.textContent = 'Enter your name');
        if (a > b) return void (err.textContent = 'The minimum duration is longer than the maximum');
        if (!Object.keys(marks).length) return void (err.textContent = 'Select at least one time slot');
        store.setNick(nick.value.trim());
        const m: Meeting = {
            id: store.newId(),
            title: title.value.trim(),
            agenda: agenda.value.trim() || undefined,
            dmin: a,
            dmax: b,
            slots: Object.keys(marks),
            responses: {
                [normNick(nick.value)]: { nick: nick.value.trim(), ts: Math.floor(Date.now() / 1000), marks },
            },
            owner: normNick(nick.value),
        };
        store.saveMeeting(m);
        go('?e=' + m.id);
    };

    const meetings = store.listMeetings();
    page({
        left: [
            h('div', { class: 'cover' }),
            h('h1', {}, 'Find a time that works for everyone'),
            h(
                'p',
                { class: 'agenda' },
                'Propose some times, send one link to the group, and see which slot fits most people, no accounts, no server',
            ),
            meetings.length
                ? card(
                      h('h2', {}, 'Your events'),
                      h(
                          'ul',
                          { class: 'plain' },
                          ...meetings.map((m) =>
                              h(
                                  'li',
                                  {},
                                  h('a', { href: '?e=' + m.id }, m.title),
                                  h('small', {}, ` · ${Object.keys(m.responses).length} replies`),
                              ),
                          ),
                      ),
                  )
                : null,
            pasteBox('Open a link or paste replies', 'Paste links here (several at once are fine)…'),
        ],
        right: [
            card(
                notice ? h('p', { class: 'notice' }, notice) : null,
                h('h2', {}, 'New event'),
                title,
                agenda,
                h('div', { class: 'row' }, h('label', {}, 'Your name', nick)),
                h('div', { class: 'row' }, h('label', {}, 'Meeting length from ', dmin), h('label', {}, ' to ', dmax)),
                h('h3', {}, 'When are you free?'),
                editor.el,
                err,
                h('button', { type: 'button', class: 'primary wide', onclick: create }, 'Create event'),
            ),
        ],
    });
}

function pasteBox(label: string, placeholder: string): HTMLElement {
    const ta = h('textarea', { rows: 3, placeholder });
    return card(
        h('h2', {}, label),
        ta,
        h(
            'button',
            {
                type: 'button',
                onclick: () => void handleLinks(decodeLinksFromText(ta.value), ta.value),
            },
            'Process',
        ),
    );
}

// Incoming links
export async function handleLinks(links: Link[], raw = ''): Promise<void> {
    if (!links.length)
        return home(raw ? 'No time-for-meet links found in that text' : 'This link is broken or not supported');
    const first = links[0];
    if (first.kind === 'invite') {
        store.saveInvite(first);
        return go('?i=' + first.id);
    }
    if (first.kind === 'final') {
        store.saveFinal(first);
        return go('?f=' + first.id);
    }
    const replies = links.filter((l): l is Extract<Link, { kind: 'reply' }> => l.kind === 'reply');
    const byMeeting = new Map<string, Meeting>();
    const stats = { added: 0, same: 0, replaced: 0, stale: 0, foreign: 0 };
    for (const r of replies) {
        const m = byMeeting.get(r.id) ?? store.getMeeting(r.id);
        if (!m) {
            stats.foreign++;
            continue;
        }
        byMeeting.set(r.id, m);
        stats[mergeReply(m, r)]++;
    }
    for (const m of byMeeting.values()) store.saveMeeting(m);
    if (!byMeeting.size) {
        return home(
            'This link is for the organizer: there is no such event in this browser, open it in the browser where the event was created, or paste it on that event page',
        );
    }
    const parts = [
        stats.added && `${stats.added} new`,
        stats.replaced && `${stats.replaced} updated`,
        stats.same && `${stats.same} duplicate`,
        stats.stale && `${stats.stale} outdated skipped`,
        stats.foreign && `${stats.foreign} for other events`,
    ].filter(Boolean);
    sessionStorage.setItem('tfm:notice', parts.join(', '));
    go('?e=' + [...byMeeting.keys()][0]);
}

// Organizer
export function organizer(m: Meeting): void {
    const notice = sessionStorage.getItem('tfm:notice');
    sessionStorage.removeItem('tfm:notice');
    const rerender = () => {
        recomputeSlots(m);
        store.saveMeeting(m);
        organizer(m);
    };

    const candBox = h('div', {});
    const tableBox = h('div', { class: 'scroll' });
    const finalOut = h('div', {});

    // Only these parts are refreshed while the owner edits times, so the grid keeps its state
    const update = () => {
        const cands = meetingCandidates(m);
        const t = tallies(m);
        const people = Object.entries(m.responses);
        const slots = [...m.slots].sort((a, b) => slotFromKey(a).start - slotFromKey(b).start);
        candBox.replaceChildren(
            cands.length
                ? h(
                      'ol',
                      { class: 'cands' },
                      ...cands
                          .slice(0, 8)
                          .map((c) =>
                              h(
                                  'li',
                                  {},
                                  dateBadge(c.start * 60000),
                                  h(
                                      'div',
                                      { class: 'cand-body' },
                                      h('strong', {}, fmtSlot(c.start, c.dur)),
                                      h('div', {}, `${c.yes} yes · ${c.maybe} maybe`),
                                      h(
                                          'div',
                                          { class: 'who' },
                                          [
                                              c.yesNicks.length ? 'Yes: ' + c.yesNicks.join(', ') : '',
                                              c.maybeNicks.length ? 'Maybe: ' + c.maybeNicks.join(', ') : '',
                                          ]
                                              .filter(Boolean)
                                              .join(' · '),
                                      ),
                                  ),
                                  h(
                                      'button',
                                      { type: 'button', onclick: () => finalizeFor(m, c.start, c.dur, finalOut) },
                                      'Pick this time',
                                  ),
                              ),
                          ),
                  )
                : h('p', { class: 'hint' }, 'No overlapping times yet'),
        );
        tableBox.replaceChildren(
            h(
                'table',
                {},
                h(
                    'thead',
                    {},
                    h(
                        'tr',
                        {},
                        h('th', {}, 'Slot'),
                        ...people.map(([, r]) => h('th', {}, r.nick, r.changed ? icon(editIcon, 'Changed') : null)),
                        h('th', {}, ''),
                    ),
                ),
                h(
                    'tbody',
                    {},
                    ...slots.map((k) => {
                        const s = slotFromKey(k);
                        return h(
                            'tr',
                            {},
                            h(
                                'td',
                                {},
                                fmtSlot(s.start, s.dur),
                                h('small', {}, ` · ${t[k]?.yes ?? 0} yes, ${t[k]?.maybe ?? 0} maybe`),
                            ),
                            ...people.map(([, r]) =>
                                h(
                                    'td',
                                    { class: 'm-' + (r.marks[k] ?? 'no') },
                                    r.marks[k] === 'yes' ? 'Yes' : r.marks[k] === 'maybe' ? 'Maybe' : 'No',
                                ),
                            ),
                            h(
                                'td',
                                {},
                                h(
                                    'button',
                                    {
                                        class: 'link',
                                        type: 'button',
                                        onclick: () => {
                                            removeSlot(m, k);
                                            rerender();
                                        },
                                    },
                                    'remove slot',
                                ),
                            ),
                        );
                    }),
                ),
            ),
        );
    };

    const ownerCells = marksToCells(m.responses[m.owner]?.marks ?? {});
    const editor = availabilityEditor({
        cells: ownerCells,
        shared: undefined,
        onChange: () => {
            m.responses[m.owner].marks = cellsToMarks(ownerCells);
            m.responses[m.owner].ts = Math.floor(Date.now() / 1000);
            recomputeSlots(m);
            store.saveMeeting(m);
            update();
        },
    });
    update();

    const others = Object.entries(m.responses).filter(([k]) => k !== m.owner);
    page({
        left: [
            ...eventHeader(m.id, m.title, m.agenda, m.dmin, m.dmax),
            card(
                h('h2', {}, 'Share'),
                h(
                    'p',
                    { class: 'hint' },
                    'Send this link to the group, it carries the slots, the tallies and the best options, but no names',
                ),
                h(
                    'button',
                    {
                        type: 'button',
                        class: 'primary wide',
                        onclick: async () =>
                            toast(await shareOrCopy(linkUrl({ kind: 'invite', ...inviteOf(m) }), m.title)),
                    },
                    'Copy / share group link',
                ),
            ),
            pasteBox('Add replies', 'Paste reply links from the chat, one per line…'),
            h(
                'p',
                {},
                h(
                    'button',
                    {
                        class: 'link danger',
                        type: 'button',
                        onclick: () => {
                            if (confirm('Delete this event from this browser?')) {
                                store.deleteMeeting(m.id);
                                go('');
                            }
                        },
                    },
                    'Delete event',
                ),
            ),
        ],
        right: [
            card(
                notice ? h('p', { class: 'notice' }, 'Replies processed: ' + notice) : null,
                h('h2', {}, 'Best times'),
                candBox,
                finalOut,
            ),
            card(h('h2', {}, 'Slots and replies'), tableBox),
            others.length
                ? card(
                      h('h2', {}, 'Participants'),
                      h(
                          'ul',
                          { class: 'plain' },
                          ...others.map(([k, r]) =>
                              h(
                                  'li',
                                  {},
                                  r.nick,
                                  r.changed ? ' (changed their reply)' : '',
                                  r.prev
                                      ? h(
                                            'button',
                                            {
                                                class: 'link',
                                                type: 'button',
                                                onclick: () => {
                                                    rollback(m, k);
                                                    rerender();
                                                },
                                            },
                                            'roll back',
                                        )
                                      : null,
                                  h(
                                      'button',
                                      {
                                          class: 'link',
                                          type: 'button',
                                          onclick: () => {
                                              delete m.responses[k];
                                              rerender();
                                          },
                                      },
                                      'delete',
                                  ),
                              ),
                          ),
                      ),
                  )
                : null,
            card(h('h2', {}, 'Your availability'), editor.el),
        ],
    });
}

export function inviteOf(m: Meeting): Invite {
    const best = Object.fromEntries(
        findCandidates(Object.values(m.responses), m.dmin, m.dmax)
            .slice(0, 5)
            .map((c) => [slotKey(c), { yes: c.yes, maybe: c.maybe }]),
    );
    return { id: m.id, title: m.title, agenda: m.agenda, dmin: m.dmin, dmax: m.dmax, slots: tallies(m), best };
}

function finalizeFor(m: Meeting, start: number, dur: number, out: HTMLElement) {
    const final: FinalLink = { id: m.id, title: m.title, slot: { start, dur } };
    const url = linkUrl({ kind: 'final', ...final });
    out.replaceChildren(
        h(
            'div',
            { class: 'final' },
            h('p', {}, h('strong', {}, 'Final time: '), fmtSlot(start, dur)),
            h(
                'button',
                { type: 'button', class: 'primary', onclick: async () => toast(await shareOrCopy(url, m.title)) },
                'Share with the group',
            ),
            h('button', { type: 'button', onclick: () => downloadIcs(final) }, 'Download .ics'),
        ),
    );
}

function downloadIcs(f: FinalLink) {
    const blob = new Blob([buildIcs(f.id, f.title, f.slot.start, f.slot.dur)], { type: 'text/calendar' });
    const a = h('a', { href: URL.createObjectURL(blob), download: 'meeting.ics' });
    a.click();
    URL.revokeObjectURL(a.href);
}

// Bob
export function bob(inv: Invite): void {
    const mine = store.getMyReply(inv.id);
    const cells: Cells = marksToCells(mine?.free ?? {});
    const shared = new Map<number, { yes: number; maybe: number }>();
    for (const [key, t] of Object.entries(inv.slots)) {
        const s = slotFromKey(key);
        for (let c = s.start / STEP; c < (s.start + s.dur) / STEP; c++) {
            const prev = shared.get(c);
            shared.set(c, { yes: Math.max(prev?.yes ?? 0, t.yes), maybe: Math.max(prev?.maybe ?? 0, t.maybe) });
        }
    }
    const nick = h('input', {
        required: true,
        maxLength: 40,
        value: mine?.nick ?? store.getNick(),
        placeholder: 'Your name',
    });
    const err = h('p', { class: 'err' });
    const local = store.getMeeting(inv.id);

    const proposed = h('div', { class: 'proposed' });
    const editor = availabilityEditor({ cells, shared, onChange: renderProposed });
    function renderProposed() {
        const sorted = Object.keys(inv.slots).sort((a, b) => slotFromKey(a).start - slotFromKey(b).start);
        proposed.replaceChildren(
            ...sorted.map((k) => {
                const s = slotFromKey(k);
                const t = inv.slots[k];
                const cur = uniformMark(cells, s.start, s.dur) ?? 'no';
                return h(
                    'div',
                    { class: 'bob-slot' },
                    h('div', {}, fmtSlot(s.start, s.dur), h('small', {}, ` · ${t.yes} yes, ${t.maybe} maybe`)),
                    h(
                        'div',
                        { class: 'seg' },
                        ...(['no', 'maybe', 'yes'] as const).map((v) =>
                            h(
                                'button',
                                {
                                    type: 'button',
                                    class: cur === v ? 'on on-' + v : '',
                                    onclick: () => {
                                        paintRange(
                                            cells,
                                            s.start / STEP,
                                            (s.start + s.dur) / STEP - 1,
                                            v === 'no' ? 'erase' : v,
                                        );
                                        editor.refresh();
                                    },
                                },
                                v === 'no' ? 'No' : v === 'maybe' ? 'Maybe' : 'Yes',
                            ),
                        ),
                    ),
                );
            }),
        );
    }
    renderProposed();

    const cands = Object.entries(inv.best)
        .map(([k, t]) => ({ ...slotFromKey(k), ...t }))
        .sort((a, b) => b.yes - a.yes || b.maybe - a.maybe);

    const send = async () => {
        if (!normNick(nick.value)) return void (err.textContent = 'Enter your name');
        const free = cellsToMarks(cells);
        if (!Object.keys(free).length) return void (err.textContent = 'Select at least one time with Yes or Maybe');
        err.textContent = '';
        store.setNick(nick.value.trim());
        const reply: ReplyLink = { id: inv.id, ts: Math.floor(Date.now() / 1000), nick: nick.value.trim(), free };
        store.saveMyReply(reply);
        toast(await shareOrCopy(linkUrl({ kind: 'reply', ...reply }), 'My reply: ' + inv.title));
    };

    page({
        left: [
            ...eventHeader(inv.id, inv.title, inv.agenda, inv.dmin, inv.dmax),
            local
                ? card(
                      h(
                          'p',
                          {},
                          'You created this event in this browser ',
                          h('a', { href: '?e=' + inv.id }, 'Open as organizer'),
                      ),
                  )
                : null,
            cands.length
                ? card(
                      h('h2', {}, 'Best options so far'),
                      h(
                          'ol',
                          { class: 'cands' },
                          ...cands.map((c) =>
                              h(
                                  'li',
                                  {},
                                  dateBadge(c.start * 60000),
                                  h(
                                      'div',
                                      { class: 'cand-body' },
                                      h('strong', {}, fmtSlot(c.start, c.dur)),
                                      h('div', {}, `${c.yes} yes · ${c.maybe} maybe`),
                                  ),
                              ),
                          ),
                      ),
                  )
                : null,
        ],
        right: [
            card(
                h('h2', {}, 'When are you free?'),
                h('label', {}, 'Your name', nick),
                Object.keys(inv.slots).length ? h('h3', {}, 'Proposed times') : null,
                proposed,
                editor.el,
                err,
                h('button', { type: 'button', class: 'primary wide', onclick: send }, 'Send my reply to the organizer'),
                h('p', { class: 'hint' }, 'You get a link, send it to the person who created the event'),
            ),
        ],
    });
}

// Final
export function finalView(f: FinalLink): void {
    page({
        left: [
            eventCover(f.id),
            h('h1', {}, f.title),
            card(
                h(
                    'div',
                    { class: 'final-when' },
                    dateBadge(f.slot.start * 60000),
                    h(
                        'div',
                        {},
                        h('strong', {}, fmtDay(f.slot.start * 60000)),
                        h(
                            'div',
                            {},
                            `${fmtTime(f.slot.start * 60000)}–${fmtTime((f.slot.start + f.slot.dur) * 60000)} (${tz})`,
                        ),
                    ),
                ),
                h(
                    'button',
                    { type: 'button', class: 'primary wide', onclick: () => downloadIcs(f) },
                    'Add to calendar (.ics)',
                ),
            ),
        ],
    });
}

// Router
export async function route(): Promise<void> {
    const q = new URLSearchParams(location.search);
    if (location.hash.length > 1) {
        const links = decodeLinksFromText(location.hash);
        history.replaceState(null, '', base() + location.search);
        return handleLinks(links, location.hash);
    }
    const e = q.get('e');
    if (e) {
        const m = store.getMeeting(e);
        return m ? organizer(m) : home('Event not found in this browser.');
    }
    const i = q.get('i');
    if (i) {
        const inv = store.getInvite(i);
        return inv ? bob(inv) : home('Invitation not found.');
    }
    const f = q.get('f');
    if (f) {
        const fin = store.getFinal(f);
        return fin ? finalView(fin) : home('Result not found.');
    }
    home();
}
