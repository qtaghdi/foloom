import { existsSync, readFileSync, statSync } from 'node:fs';
import { resolve } from 'node:path';

const staticDirectory = resolve(process.env.EMBEDDED_STATIC_DIR ?? 'internal/transport/httpapi/static');
const browserEntry = resolve(staticDirectory, 'index.html');
const appEntry = resolve(staticDirectory, 'app.html');

const fail = (message) => {
  console.error(`Embedded UI verification failed: ${message}`);
  console.error('Run make web-build before building the release executable.');
  process.exit(1);
};

const readRequired = (path, label, marker = 'Workbook editor') => {
  if (!existsSync(path) || !statSync(path).isFile()) {
    fail(`${label} is missing at ${path}`);
  }
  const content = readFileSync(path, 'utf8');
  if (!content.includes(marker)) {
    fail(`${label} does not contain the expected application marker`);
  }
  return content;
};

const app = readRequired(appEntry, 'MCP App entry');
function checkBrowserAssets(entry, label, marker, assetLabel) {
  const html = readRequired(entry, label, marker);
  const assets = [...html.matchAll(/(?:src|href)="(\/assets\/[^"]+)"/g)].map((match) => match[1]);
  if (assets.length < 2) fail(`${label} does not reference both JavaScript and CSS assets`);
  for (const asset of assets) {
    const path = resolve(staticDirectory, asset.slice(1));
    if (!existsSync(path) || !statSync(path).isFile() || statSync(path).size === 0) fail(`${assetLabel} asset ${asset} is missing or empty`);
  }
  return assets.length;
}
const referencedAssets = checkBrowserAssets(browserEntry, 'browser entry', undefined, 'browser')
  + checkBrowserAssets(resolve(staticDirectory, 'docx.html'), 'DOCX browser entry', 'DOCX', 'DOCX')
  + checkBrowserAssets(resolve(staticDirectory, 'pptx.html'), 'PPTX browser entry', 'PPTX', 'PPTX');
if (/(?:src|href)="\/assets\//.test(app)) {
  fail('MCP App entry is not self-contained');
}
if (!app.includes('<script') || !app.includes('<style')) {
  fail('MCP App entry does not contain inlined script and style content');
}

console.log(`Embedded UI verification passed: ${referencedAssets} browser assets and one self-contained MCP App bundle`);
