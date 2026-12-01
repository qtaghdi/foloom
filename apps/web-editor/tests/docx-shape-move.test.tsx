import { render } from 'solid-js/web';
import { expect, it, vi } from 'vitest';
import { snapshotSchema } from '../src/docx/contracts';
import { DocumentShapeToolbar } from '../src/docx/document-objects';

it('exposes only supported shape directions and uses the selected run ID', () => {
  const host = document.createElement('div');
  document.body.append(host);
  const snapshot = snapshotSchema.parse({
    id: 'doc', name: 'shape.docx', revision: 1, sequence: 0, warnings: [],
    blocks: [{ id: 'para', type: 'paragraph', paragraph: {
      id: 'para', structureEditable: false,
      runs: [{ id: 'line', text: '', editable: false, bold: false, italic: false, object: {
        kind: 'shape', editable: true, moveShapeUp: true,
        line: { widthEmu: 914400, heightEmu: 457200, stroke: '0F766E' },
      } }, { id: 'rectangle', text: '', editable: false, bold: false, italic: false, object: {
        kind: 'shape', editable: true, moveShapeDown: true,
        rectangle: { widthEmu: 914400, heightEmu: 457200, fill: '167D79', stroke: '0F766E' },
      } }],
    } }],
  });
  const onApply = vi.fn(() => true);
  const dispose = render(() => <DocumentShapeToolbar
    snapshot={snapshot} pending={false} disabled={false} onApply={onApply}
  />, host);
  try {
    const buttons = Array.from(host.querySelectorAll('button'));
    const button = (label: string) => buttons.find(candidate => candidate.textContent === label);
    expect(button('선 아래로 이동')).toBeUndefined();
    expect(button('사각형 위로 이동')).toBeUndefined();
    button('선 위로 이동')?.click();
    button('사각형 아래로 이동')?.click();
    expect(onApply.mock.calls).toEqual([
      [{ type: 'move_shape_up', targetId: 'line' }],
      [{ type: 'move_shape_down', targetId: 'rectangle' }],
    ]);
  } finally {
    dispose();
    host.remove();
  }
});
