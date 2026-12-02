import { createSignal } from 'solid-js';
import { render } from 'solid-js/web';
import { expect, it, vi } from 'vitest';
import type { Run } from '../src/docx/contracts';
import { DocumentReferenceToolbar } from '../src/docx/document-reference-toolbar';

it('describes cached page numbers for each list update action', () => {
  const host = document.createElement('div');
  document.body.append(host);
  const [referenceLists, setReferenceLists] = createSignal<Run[]>([]);
  const onApply = vi.fn(() => true);
  const dispose = render(() => <DocumentReferenceToolbar
    figures={[]} tables={[]} links={[]} notes={[]} referenceLists={referenceLists()}
    dateFields={[]} pendingReferences={[]} bookmarks={[]} pending={false}
    disabled={false} onApply={onApply}
  />, host);

  try {
    expect(host.textContent).not.toContain('쪽 번호는 Word');
    const kinds = ['toc', 'figure_list', 'table_list'] as const;
    setReferenceLists(kinds.map(kind => ({
      id: kind, text: '', editable: false, bold: false, italic: false,
      object: { kind, editable: true },
    })));
    const buttons = [...host.querySelectorAll<HTMLButtonElement>('button[aria-describedby]')];
    expect(buttons.map(button => button.textContent)).toEqual([
      '목차 제목 업데이트', '그림 목록 업데이트', '표 목록 업데이트',
    ]);
    for (const button of buttons) {
      const description = document.getElementById(button.getAttribute('aria-describedby') ?? '');
      expect(description?.textContent).toContain('쪽 번호는 Word 또는 LibreOffice Writer');
    }
    buttons[0]?.click();
    buttons[1]?.click();
    expect(onApply.mock.calls).toEqual([
      [{ type: 'update_reference', targetId: 'toc', reference: { action: 'update_toc' } }],
      [{ type: 'update_reference', targetId: 'figure_list', reference: { action: 'update_caption_list' } }],
    ]);
  } finally {
    dispose();
    host.remove();
  }
});
