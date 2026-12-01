import { readFileSync, writeFileSync } from 'node:fs';

const root = new URL('../', import.meta.url);
const read = (file) => readFileSync(new URL(file, root), 'utf8');
const icon = read('docs/brand/foloom-app-icon.svg').trim();
const logo = read('docs/brand/foloom-wordmark.svg').trim();
const favicon = `<link rel="icon" type="image/svg+xml" href="data:image/svg+xml,${encodeURIComponent(icon)}">`;
const landing = 'internal/transport/httpapi/landing.html';
const entries = ['app', 'index', 'docx', 'pptx'].map((name) => `apps/web-editor/${name}.html`).concat(landing);
const check = process.argv.includes('--check');
let stale = false;

for (const file of entries) {
  const original = read(file);
  const existingIcon = /<link rel="icon"[^>]*>/;
  let updated = existingIcon.test(original)
    ? original.replace(existingIcon, favicon)
    : original.replace('</head>', `  ${favicon}\n</head>`);
  if (file === landing) {
    const mark = /<!-- brand:wordmark -->[\s\S]*?<!-- \/brand:wordmark -->/;
    if (!mark.test(updated)) throw new Error(`Missing wordmark slot in ${file}`);
    updated = updated.replace(mark, `<!-- brand:wordmark -->${logo}<!-- /brand:wordmark -->`);
  }
  if (updated === original) continue;
  if (check) {
    stale = true;
    console.error(`Outdated brand artwork in ${file}. Run node scripts/sync-brand.mjs.`);
  } else {
    writeFileSync(new URL(file, root), updated);
  }
}
if (stale) process.exitCode = 1;
