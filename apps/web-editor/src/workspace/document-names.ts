export type CreatedDocumentKind = 'docx' | 'xlsx' | 'pptx';

export function documentName(input: string, kind: CreatedDocumentKind): string | undefined {
  let name = input.trim().normalize('NFC');
  if (!name || name.startsWith('.') || /[/\\:*?"<>|\p{Cc}]/u.test(name) ||
      /^(CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])(?:\.|$)/i.test(name)) return;

  const extension = `.${kind}`;
  if (!name.toLowerCase().endsWith(extension)) {
    if (/\.(xlsx|xls|pdf|pptx|ppt|docx|doc|txt)$/i.test(name)) return;
    name += extension;
  }
  if (new TextEncoder().encode(name).length > 240 || name.slice(0, -extension.length).endsWith('.')) return;
  return name;
}

export function uniqueDocumentName(base: string, names: string[], kind: CreatedDocumentKind): string {
  const used = new Set(names.map(name => name.normalize('NFC').toLowerCase()));
  for (let count = 1; count <= 9; count++) {
    const name = documentName(`${base}${count === 1 ? '' : ` (${count})`}`, kind)!;
    if (!used.has(name.toLowerCase())) return name;
  }
  return documentName(`${base} (10)`, kind)!;
}
