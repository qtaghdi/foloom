import { spawnSync } from 'node:child_process';
import assert from 'node:assert/strict';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

function metadata(linkedIssues = '', followup = '', problem = '문제를 기록합니다.') {
  return `## 연결된 이슈

${linkedIssues}

## 문제

${problem}

## 범위
## 제외 범위
## 변경 사항
## 검증
## 영향
## 후속 작업

${followup}`;
}

function verify(body, title = 'fix(ci): verify linked issues') {
  const result = spawnSync(process.execPath, [fileURLToPath(new URL('./check-pr-policy.mjs', import.meta.url))], {
    env: { ...process.env, PR_TITLE: title, PR_BODY: body }, encoding: 'utf8',
  });
  if (result.error) throw result.error;
  return result;
}

test('accepts complete, mixed, and partial linked issue sections', () => {
  assert.equal(verify(metadata('Closes #438')).status, 0);
  assert.equal(verify(metadata('Closes #438\nFixes #440\nRefs #95, #96')).status, 0);
  assert.equal(verify(metadata('- Refs #95, #97\n- Refs #440', '네이티브 재저장을 검증합니다.')).status, 0);
});

test('requires follow-up text when the issue references are only partial', () => {
  for (const followup of ['', '<!-- 재입력 -->', '```\n재열기 검증\n```']) {
    const result = verify(metadata('Refs #95', followup));
    assert.equal(result.status, 1);
    assert.match(result.stderr, /when using Refs only/);
  }
});

test('rejects missing, misleading, and invalid linked references', () => {
  for (const linked of ['', 'Refs #0', 'Refs #01', 'Refs #95, #abc', 'Closes #12abc',
    '<!-- Closes #438 -->', '`Closes #438`', '```\nCloses #438\n```', '> Closes #438']) {
    assert.equal(verify(metadata(linked, '이후 검증합니다.', 'Closes #123')).status, 1, linked);
  }
  const mixed = verify(metadata('Closes #438\nRefs #0'));
  assert.equal(mixed.status, 1);
  assert.match(mixed.stderr, /Invalid issue reference/);
});

test('retains checks for the title and genuine required headings', () => {
  assert.equal(verify(metadata('Closes #443'), 'metadata change').status, 1);
  assert.equal(verify(metadata('Closes #443').replace('## 검증', '<!-- ## 검증 -->')).status, 1);
  assert.equal(verify(metadata('Closes #443').replace('## 검증', '```\n## 검증\n```')).status, 1);
});
