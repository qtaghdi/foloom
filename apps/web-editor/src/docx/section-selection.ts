import { createEffect, createMemo, createSignal, on } from 'solid-js';
import type { SectionInfo } from './contracts';

export function createSectionSelection(sections: () => SectionInfo[], documentId: () => string | undefined) {
  const scope = createMemo(() => JSON.stringify([
    documentId(), sections().map(section => [section.startBlock, section.endBlock]),
  ]));
  const [choice, setChoice] = createSignal<{ scope: string; index: number }>();
  createEffect(on(scope, active => setChoice(current => current?.scope === active ? current : undefined)));
  // Section IDs are write targets for one revision. Keep the visible choice
  // for the same document and boundaries while submitting the current ID.
  const selectedIndex = createMemo(() => {
    const current = choice();
    return current && current.scope === scope() ? current.index : 0;
  });
  const selected = () => sections()[selectedIndex()];
  function select(value: string) {
    const index = Number(value);
    if (Number.isInteger(index) && sections()[index]) setChoice({ scope: scope(), index });
  }
  return { selected, selectedIndex, select };
}
