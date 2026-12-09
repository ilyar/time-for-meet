import type { Cell } from '@ton/core';
import { runtimeBy } from '@ton-community/tlb-runtime';

import meetSchema from './meet.tlb?raw';
import type { Link } from './meet.d';

// Schema of the #m= links, times are minutes since epoch (UTC) and multiples of 15
// Slot key (48 bits) = start * 65536 + dur (minutes)
const runtime = runtimeBy<Link>(meetSchema, { autoText: false, maxSnakeDepth: 2048 });

export function encodeLinkCell(value: Link): Cell {
    return runtime.encodeCell(value);
}

export function decodeLinkCell(cell: Cell): Link {
    return runtime.decodeCell(cell, { rootType: 'Link', exact: true });
}
