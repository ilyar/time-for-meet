const base = require('@ton/toolchain');
const { globals } = require('@ton/toolchain');

module.exports = [
    ...base,
    {
        // Keep the generated types identical to runtime.toTypeScript()
        files: ['src/schema/meet.d.ts'],
        rules: { 'prettier/prettier': 'off' },
    },
    {
        files: ['src/**/*.ts'],
        languageOptions: { globals: globals.browser },
        // TypeScript checks undefined names itself, including DOM types such as HTMLElementTagNameMap
        rules: { 'no-undef': 'off' },
    },
];
