// Shared helpers for unit tests, never imported by the app
import { slotKey } from './model';

const T0 = 29_000_000; // minutes, multiple of 15

/** Minutes since epoch for a time of the test day */
export const hm = (h: number, m = 0) => T0 + h * 60 + m;

/** Slot key for a range from `start` to `end` in minutes */
export const k = (start: number, end: number) => slotKey({ start, dur: end - start });
