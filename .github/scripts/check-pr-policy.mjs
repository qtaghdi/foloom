const title = process.env.PR_TITLE ?? '';
const body = process.env.PR_BODY ?? '';
const errors = [];

const titlePattern = /^(feat|fix|docs|refactor|test|build|ci|chore|perf|revert|security)(\([a-z0-9][a-z0-9-]*\))?!?: [a-z0-9].+$/;
if (!titlePattern.test(title)) {
  errors.push('PR title must follow Conventional Commits with an allowed type.');
}
if (title.length > 72) {
  errors.push('PR title must be 72 characters or fewer.');
}
if (title.endsWith('.')) {
  errors.push('PR title must not end with a period.');
}
if (title.includes('\u2014') || body.includes('\u2014')) {
  errors.push('PR title and body must not contain em dash characters.');
}

const requiredHeadings = [
  '## 연결된 이슈',
  '## 문제',
  '## 범위',
  '## 제외 범위',
  '## 변경 사항',
  '## 검증',
  '## 영향',
  '## 후속 작업',
];

function readableSections(markdown) {
  const sections = new Map();
  let current;
  let fence;
  for (const line of markdown.replace(/<!--[\s\S]*?(?:-->|$)/g, '').split(/\r?\n/)) {
    const marker = line.match(/^ {0,3}(`{3,}|~{3,})(.*)$/);
    if (fence) {
      if (marker && marker[1][0] === fence[0] && marker[1].length >= fence.length && !marker[2].trim()) fence = undefined;
      continue;
    }
    if (marker) {
      fence = marker[1];
      continue;
    }
    if (/^## (?!#)\S/.test(line)) {
      current = line.trimEnd();
      if (!sections.has(current)) sections.set(current, []);
    } else if (current) {
      sections.get(current).push(line);
    }
  }
  return sections;
}

const sections = readableSections(body);
for (const heading of requiredHeadings) {
  if (!sections.has(heading)) {
    errors.push(`PR body is missing required heading: ${heading}`);
  }
}

const closingKeyword = /^(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)\b/i;
const closingReference = /^(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)\s+#[1-9]\d*$/i;
const partialReference = /^refs\s+#[1-9]\d*(?:\s*,\s*#[1-9]\d*)*$/i;
let closes = false;
let refers = false;
for (const line of sections.get('## 연결된 이슈') ?? []) {
  const link = line.trim().replace(/^[-*+]\s+/, '');
  if (closingReference.test(link)) closes = true;
  else if (partialReference.test(link)) refers = true;
  else if (closingKeyword.test(link) || /^refs\b/i.test(link)) errors.push(`Invalid issue reference: ${link}`);
}
if (!closes && !refers) {
  errors.push('Add at least one Closes #123 or Refs #123 line under ## 연결된 이슈.');
}
if (!closes && refers && !sections.get('## 후속 작업')?.some(line => line.trim())) {
  errors.push('Describe the remaining acceptance criteria or work under ## 후속 작업 when using Refs only.');
}

if (errors.length > 0) {
  for (const error of errors) {
    console.error(`::error::${error}`);
  }
  process.exit(1);
}

console.log('Pull request metadata policy passed.');
