import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = new URL('../', import.meta.url);
const skills = new URL('.agents/skills/', root);
const folders = readdirSync(skills, { withFileTypes: true })
  .filter((entry) => entry.isDirectory()).map((entry) => entry.name).sort();
const catalog = readFileSync(new URL('docs/skills.md', root), 'utf8');
const problems = [];

function markdownFiles(folder) {
  return readdirSync(folder, { withFileTypes: true }).flatMap((entry) => {
    const path = join(folder, entry.name);
    if (entry.isDirectory()) return markdownFiles(path);
    return entry.name.endsWith('.md') ? [path] : [];
  });
}

function checkLinks(source, content) {
  for (const [, href] of content.matchAll(/\]\((\.\.?\/[^\s)]+)\)/g)) {
    const target = decodeURIComponent(href.split('#', 1)[0]);
    if (!existsSync(resolve(dirname(source), target))) problems.push(`${source}: missing ${href}`);
  }
}

for (const name of folders) {
  const folder = new URL(`.agents/skills/${name}/`, root);
  const source = new URL('SKILL.md', folder);
  if (!existsSync(source)) {
    problems.push(`${name}: SKILL.md is missing`);
    continue;
  }

  const content = readFileSync(source, 'utf8');
  const metadata = content.match(/^---\r?\n([\s\S]+?)\r?\n---\r?\n/)?.[1];
  if (metadata?.match(/^name:\s*(.+)$/m)?.[1].trim() !== name ||
      !/^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(name) || !metadata?.match(/^description:\s*\S.+$/m)) {
    problems.push(`${name}: frontmatter must provide the matching name and a description`);
  }
  if (!catalog.includes(`../.agents/skills/${name}/SKILL.md`)) problems.push(`${name}: catalog link is missing`);

  // These are links to repository resources, independent of the checkout location.
  for (const file of markdownFiles(fileURLToPath(folder))) checkLinks(file, readFileSync(file, 'utf8'));
}
checkLinks(fileURLToPath(new URL('docs/skills.md', root)), catalog);

if (problems.length) {
  console.error(problems.join('\n'));
  process.exitCode = 1;
} else {
  console.log(`Verified ${folders.length} skills and their repository references`);
}
