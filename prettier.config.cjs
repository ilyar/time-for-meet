const base = require('@ton/toolchain/prettier');

module.exports = {
    ...base,
    // Package managers write JSON with two spaces, keep YAML and Markdown the same way
    overrides: [{ files: ['*.json', '*.yml', '*.yaml', '*.md'], options: { tabWidth: 2 } }],
};
