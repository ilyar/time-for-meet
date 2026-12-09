import type { Invite, Meeting, ReplyLink, FinalLink } from './model';

const read = <T>(key: string, fallback: T): T => {
    try {
        const v = localStorage.getItem(key);
        return v ? (JSON.parse(v) as T) : fallback;
    } catch {
        return fallback;
    }
};
const write = (key: string, value: unknown) => localStorage.setItem(key, JSON.stringify(value));

export const getNick = () => localStorage.getItem('tfm:nick') ?? '';
export const setNick = (n: string) => localStorage.setItem('tfm:nick', n);

export const listMeetings = () => Object.values(read<Record<string, Meeting>>('tfm:meetings', {}));
export const getMeeting = (id: string): Meeting | undefined => read<Record<string, Meeting>>('tfm:meetings', {})[id];
export function saveMeeting(m: Meeting) {
    const all = read<Record<string, Meeting>>('tfm:meetings', {});
    all[m.id] = m;
    write('tfm:meetings', all);
}
export function deleteMeeting(id: string) {
    const all = read<Record<string, Meeting>>('tfm:meetings', {});
    delete all[id];
    write('tfm:meetings', all);
}

export const getInvite = (id: string): Invite | undefined => read<Record<string, Invite>>('tfm:invites', {})[id];
export function saveInvite(i: Invite) {
    const all = read<Record<string, Invite>>('tfm:invites', {});
    all[i.id] = i;
    write('tfm:invites', all);
}

export const getFinal = (id: string): FinalLink | undefined => read<Record<string, FinalLink>>('tfm:finals', {})[id];
export function saveFinal(f: FinalLink) {
    const all = read<Record<string, FinalLink>>('tfm:finals', {});
    all[f.id] = f;
    write('tfm:finals', all);
}

/** Bob's last reply to an event, so the form remembers his marks */
export const getMyReply = (id: string): ReplyLink | undefined => read<Record<string, ReplyLink>>('tfm:replies', {})[id];
export function saveMyReply(r: ReplyLink) {
    const all = read<Record<string, ReplyLink>>('tfm:replies', {});
    all[r.id] = r;
    write('tfm:replies', all);
}

export function newId(): string {
    const b = crypto.getRandomValues(new Uint8Array(8));
    return [...b].map((x) => x.toString(16).padStart(2, '0')).join('');
}
