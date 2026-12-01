import { render } from 'solid-js/web';
import { expect, it, vi } from 'vitest';
import { snapshotSchema } from '../src/docx/contracts';
import { DocumentObjectTextToolbar } from '../src/docx/document-object-text-toolbar';

it('sends the chosen chart series and only its current value and point', () => {
  const host = document.createElement('div');
  document.body.append(host);
  const snapshot = snapshotSchema.parse({
    id: 'doc', name: 'chart.docx', revision: 1, sequence: 0, warnings: [],
    blocks: [{ id: 'para', type: 'paragraph', paragraph: {
      id: 'para', structureEditable: false,
      runs: [{ id: 'chart', text: '', editable: false, bold: false, italic: false, object: {
        kind: 'chart', editable: true, text: '분기 실적',
        chartSeries: [{ name: '서울', values: ['7', '3.5'] }, { name: '대구', values: ['12', '14'] }],
      } }],
    } }],
  });
  const onApply = vi.fn(() => true);
  const dispose = render(() => <DocumentObjectTextToolbar
    snapshot={snapshot} kind="chart" pending={false} disabled={false} onApply={onApply}
  />, host);
  try {
    const changeSelection = (select: HTMLSelectElement, value: string) => {
      select.value = value;
      select.dispatchEvent(new Event('change', { bubbles: true }));
    };
    changeSelection(host.querySelector('select[aria-label="편집할 차트"]')!, 'chart');
    const series = host.querySelector<HTMLSelectElement>('select[name=chartSeries]')!;
    const point = host.querySelector<HTMLSelectElement>('select[aria-label="편집할 차트 데이터"]')!;
    const value = () => host.querySelector<HTMLInputElement>('input[name=chartValue]')!;
    expect(series.options[1].textContent).toContain('대구');
    changeSelection(point, '1');
    expect(value().value).toBe('3.5');
    changeSelection(series, '1');
    expect(point.value).toBe('0');
    expect(value().value).toBe('12');
    changeSelection(point, '1');
    expect(value().value).toBe('14');
    value().value = '25.25';
    value().form?.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    expect(onApply).toHaveBeenCalledExactlyOnceWith({
      type: 'update_chart_value', targetId: 'chart',
      chartValue: { series: 1, point: 1, expectedValue: '14', value: '25.25' },
    });
  } finally {
    dispose();
    host.remove();
  }
});
