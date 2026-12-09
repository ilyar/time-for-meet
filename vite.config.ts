import { readFile } from 'node:fs/promises';

import { optimize } from 'svgo';
import type { Config } from 'svgo';
import type { Plugin } from 'vite';
import { defineConfig } from 'vite';
import { nodePolyfills } from 'vite-plugin-node-polyfills';

/** SVGO options for the build: the smallest output, without the comments kept in the sources */
const svgoBuild: Config = {
    multipass: true,
    plugins: [{ name: 'preset-default', params: { overrides: { removeComments: { preservePatterns: false } } } }],
} as const;

const minifySvg = (svg: string) => optimize(svg, svgoBuild).data;

/** Shortest safe data URL for an SVG inside CSS `url("...")`: single quotes and only the reserved characters escaped */
const svgDataUrl = (svg: string) =>
    'data:image/svg+xml,' +
    svg.replace(/"/g, "'").replace(/%/g, '%25').replace(/#/g, '%23').replace(/</g, '%3C').replace(/>/g, '%3E');

/** Minifies every SVG of the build: imported icons become data URLs, emitted files such as the favicon are rewritten */
function svgMinify(): Plugin {
    return {
        name: 'svg-minify',
        apply: 'build',
        enforce: 'pre',
        async load(id) {
            if (!id.endsWith('.svg')) return null;
            const svg = minifySvg(await readFile(id, 'utf8'));
            return `export default ${JSON.stringify(svgDataUrl(svg))};`;
        },
        generateBundle(_, bundle) {
            for (const asset of Object.values(bundle)) {
                if (asset.type === 'asset' && asset.fileName.endsWith('.svg')) {
                    asset.source = minifySvg(String(asset.source));
                }
            }
        },
    };
}

export default defineConfig({
    base: './',
    plugins: [svgMinify(), nodePolyfills({ include: ['buffer'], globals: { Buffer: true } })],
    build: { target: 'es2022' },
});
