import type { Operation } from './contracts';

export function utf8Length(text: string): number {
  let bytes = 0;
  for (const character of text) {
    const code = character.codePointAt(0)!;
    bytes += code <= 0x7f ? 1 : code <= 0x7ff ? 2 : code <= 0xffff ? 3 : 4;
  }
  return bytes;
}
export function validateRunText(text: string): string {
  if (/[\u0000-\u0008\u000b-\u001f\ufffe\uffff\ud800-\udfff]/u.test(text)) return '이 입력에는 지원하지 않는 문자가 있습니다. 내용을 복사한 뒤 지원하지 않는 문자를 수정하세요.';
  if (utf8Length(text) > 64 * 1024) return '한 입력은 UTF-8 64 KiB 이하여야 합니다. 내용을 줄인 뒤 저장하세요.';
  return '';
}
export function validChartValue(value: string): boolean {
  return value.length <= 64 && /^[-+]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][-+]?[0-9]{1,3})?$/.test(value) &&
    Math.abs(Number(value)) <= 1e15;
}
export function validateDrafts(sessionId: string, revision: number, operations: Operation[]): string {
  if (operations.length > 1000) return '한 번에 1,000개 입력까지 저장할 수 있습니다. 수정 범위를 줄이세요.';
  if (operations.filter(op=>op.type==='define_list').length>32) return '한 번에 새 목록은 32개까지 만들 수 있습니다. 실행 취소 후 작업을 나누어 저장하세요.';
  let textBytes = 0;
  for (const operation of operations) {
    if(operation.type==='move_picture_caption_up'||operation.type==='move_picture_caption_down'||operation.type==='move_picture_caption_previous_cell'||operation.type==='move_picture_caption_next_cell'||operation.type==='update_table'||operation.type==='move_bookmark_up'||operation.type==='move_bookmark_down'||operation.type==='move_hyperlink_up'||operation.type==='move_hyperlink_down'||operation.type==='move_note_up'||operation.type==='move_note_down'||operation.type==='move_comment_up'||operation.type==='move_comment_down'||
      operation.type==='accept_revision'||operation.type==='reject_revision'||operation.type==='track_run_bold'||operation.type==='track_run_format'||operation.type==='restart_compound_sublevel'||operation.type==='track_paragraph_alignment'||operation.type==='track_paragraph_merge'||operation.type==='insert_chart'||operation.type==='resize_chart'||operation.type==='resize_textbox'||operation.type==='delete_textbox'||operation.type==='delete_chart'||operation.type==='unwrap_control'||operation.type==='update_shape_anchor'||operation.type==='move_shape_up'||operation.type==='move_shape_down'||operation.type==='move_chart_up'||operation.type==='move_chart_down'||operation.type==='update_chart_value'||operation.type==='insert_line'||operation.type==='resize_line'||operation.type==='delete_line'||operation.type==='insert_rectangle'||operation.type==='update_rectangle_colors'||operation.type==='delete_rectangle'||operation.type==='resize_rectangle')continue;
    if(operation.type==='insert_smartart'||operation.type==='delete_smartart'||operation.type==='resize_smartart'||operation.type==='move_smartart_up'||operation.type==='move_smartart_down'||operation.type==='update_smartart_structure'||operation.type==='update_embedded_package'||operation.type==='define_list'||operation.type==='update_image'||operation.type==='update_reference'||operation.type==='add_comment'||operation.type==='resolve_comment'||operation.type==='reopen_comment'||operation.type==='update_math'||operation.type==='reply_comment')continue;
    if(operation.type==='insert_control_checkbox') {
      const error = validateRunText(operation.checkbox.label??'');
      if (error) return error;
      continue;
    }
    if(operation.type==='update_control_checkbox') continue;
    if(operation.type==='insert_repeat_section') {
      const {title, items} = operation.repeatSectionInsert;
      for (const text of [title, ...items]) {
        const error = validateRunText(text);
        if (error) return error;
        if (/[\t\r\n]/.test(text)) return '반복 구역 제목과 항목에는 탭이나 줄바꿈을 넣을 수 없습니다.';
      }
      continue;
    }
    if(operation.type==='update_default_tab_stop') {
      if(!Number.isInteger(operation.defaultTabStop)||operation.defaultTabStop<1||operation.defaultTabStop>32767) return '기본 탭 간격은 0.05~1638.35pt여야 합니다.';
      continue;
    }
    if(operation.type==='define_style' && (operation.styleDefinition.paragraph?.tabs?.length??0)>32) {
      return '한 스타일의 탭 위치는 한 번에 32개까지 변경할 수 있습니다. 실행 취소 후 나누어 저장하세요.';
    }
    const texts = operation.type==='update_section' ? (operation.section.headerFooters??[]).flatMap(slot=>slot.text===undefined?[]:[slot.text]) : operation.type === 'define_style' || operation.type === 'update_header_parity' || operation.type === 'update_boundary' ? [] : operation.type === 'replace_paragraphs' ? operation.paragraphs.flatMap(p => p.runs.map(r => r.text)) : [operation.text];
    for (const text of texts) { const error = validateRunText(text); if (error) return error; textBytes += utf8Length(text); }
    if(operation.type!=='define_style'&&operation.type!=='update_section'&&operation.type!=='update_header_parity'&&operation.type!=='update_boundary')textBytes += utf8Length(operation.expectedText);
    if (textBytes > 1024 * 1024) return '한 번에 저장할 수 있는 범위를 넘었습니다. 변경을 나누어 저장하세요.';
  }
  if (utf8Length(JSON.stringify({ sessionId, baseRevision: revision, operations })) > 1024 * 1024) return '저장 요청이 1 MiB를 넘습니다. 변경을 나누어 저장하세요.';
  return '';
}
