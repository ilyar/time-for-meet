// Link packing: BoC → base64url
const MAX_BOC_BYTES = 1024 * 1024;

function base64url(bytes: Uint8Array): string {
    let bin = '';
    for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
    return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

function fromBase64url(text: string): Uint8Array {
    if (!/^[A-Za-z0-9_-]+$/.test(text)) throw new Error('Invalid base64url');
    const b64 = text.replace(/-/g, '+').replace(/_/g, '/');
    const bin = atob(b64 + '='.repeat((4 - (b64.length % 4)) % 4));
    return Uint8Array.from(bin, (c) => c.charCodeAt(0));
}

/** Plain base64url of the BoC */
export function encodeContainer(bytes: Uint8Array): string {
    if (bytes.length > MAX_BOC_BYTES) throw new Error('Share exceeds 1 MiB');
    return base64url(bytes);
}

export function decodeContainer(value: string): Uint8Array {
    if (!value || value.length > Math.ceil((MAX_BOC_BYTES * 4) / 3)) throw new Error('Bad share size');
    return fromBase64url(value);
}
