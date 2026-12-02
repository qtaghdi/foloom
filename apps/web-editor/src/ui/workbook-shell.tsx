import { FileActions } from './file-actions';
import { OfficePrint } from './office-print';
import type { DocumentCheckpoint } from '../transport/document-files';
import type { DownloadedFile } from '../transport/document-files';
import { t, localizeMessage, source } from '../i18n';
import { DocumentSearch, type SearchResults } from './document-search';
import { Show, createSignal } from 'solid-js';
import { AppView } from './app-view';
import { StatusPanel } from './status-panel';
import { EditorHeader, quietButtonClass } from './editor-chrome';

import { ActivityPanel } from './activity-panel';
import { WorkbookValidation, type ValidationActions } from './workbook-validation';
import { WorkbookConditional, type ConditionalActions } from './workbook-conditional';
import { WorkbookPivot, type PivotActions } from './workbook-pivot';
import { WorkbookChart, type WorkbookChartActions } from './workbook-chart';
import { WorkbookPicture, type WorkbookPictureActions } from './workbook-picture';
import { WorkbookTable, type TableActions } from './workbook-table';
import { WorkbookTableFilter, type TableFilterActions } from './workbook-table-filter';

export function WorkbookShell(props: { view: AppView; print?: () => DocumentCheckpoint | undefined; search?: (query: string) => Promise<SearchResults>; save?: () => Promise<boolean>; download?: () => Promise<DownloadedFile | undefined>; validation?: ValidationActions; conditional?: ConditionalActions; table?: TableActions; picture?: WorkbookPictureActions; chart?: WorkbookChartActions; tableFilter?: TableFilterActions; pivot?: PivotActions }) {
  const state = props.view.state;
  const rulesDisabled = () => !state().revision || Boolean(state().externalDataReadOnly) || ['pending', 'conflict', 'recovery'].includes(state().status);
  const [warningsOpen, setWarningsOpen] = createSignal(false);
  return <>
    <a class="skip-link" href="#spreadsheet">{t('skipToContent')}</a>
    <div id="app-shell" class="flex h-full min-h-0 flex-col overflow-hidden">
      <EditorHeader name={state().name === source('openingDocument') ? t('openingDocument') : state().name} kind={t('spreadsheet')} nameId="workbook-name" statusId="revision-status"
        message={state().externalDataReadOnly && ['ready', 'success'].includes(state().status) ? t('workbookReadOnly') : state().message} status={state().status} onActivity={props.view.activity.toggle} activityOpen={props.view.activity.open()}
        actions={<>
          <Show when={props.save}>{(save) => <FileActions saveID="save-workbook" saveDisabled={Boolean(state().externalDataReadOnly)} disabled={!state().revision || Boolean(state().fileBusy) || ['conflict', 'recovery'].includes(state().status)} downloadAvailable={Boolean(props.download)} onSave={save()} onDownload={async () => props.download?.()}/>}</Show>
          <Show when={props.print}>{(print) => <OfficePrint format="xlsx" checkpoint={print()} disabled={Boolean(state().fileBusy) || ['pending', 'conflict', 'recovery'].includes(state().status)}/>}</Show>
          <Show when={props.validation}>{(actions) => <WorkbookValidation actions={actions()} disabled={rulesDisabled()}/>}</Show>
          <Show when={props.conditional}>{(actions) => <WorkbookConditional actions={actions()} disabled={rulesDisabled()}/>}</Show>
          <Show when={props.chart}>{(actions) => <WorkbookChart actions={actions()} disabled={rulesDisabled()}/>}</Show>
          <Show when={props.picture}>{(actions) => <WorkbookPicture actions={actions()} disabled={rulesDisabled()}/>}</Show>
          <Show when={props.table}>{(actions) => <WorkbookTable actions={actions()} disabled={rulesDisabled()}/>}</Show>
          <Show when={props.pivot}>{(actions) => <WorkbookPivot actions={actions()} disabled={rulesDisabled()}/>}</Show>
          <Show when={props.tableFilter}>{(actions) => <WorkbookTableFilter actions={actions()} disabled={rulesDisabled()}/>}</Show>
          <Show when={props.search}>{(search) => <DocumentSearch version={`${state().name}:${state().revision}:${state().status}`} search={search()} hint={t('searchSavedValuesAcrossAllSheetsIgnoringCase')}/>}</Show>
          <Show when={state().presence}><span id="ai-presence" class="max-w-40 truncate text-xs text-teal-800 max-sm:sr-only" role="status" aria-live="polite">{state().presence}</span></Show>
          <Show when={state().warning}><button type="button" class={quietButtonClass} aria-expanded={warningsOpen()} aria-controls="workbook-notices" onClick={() => setWarningsOpen(!warningsOpen())}>{t('compatibility')}</button></Show>
        </>}/>
      <Show when={state().externalDataReadOnly}><p role="status" class="shrink-0 border-b border-amber-200 bg-amber-50 px-4 py-2 text-xs text-slate-800">{t('externalWorkbookReadOnly')}</p></Show>
      <Show when={state().warning} keyed>{(panel) => <div id="workbook-notices" hidden={!warningsOpen()}>
        <StatusPanel id="feature-warnings" panel={panel} initiallyExpanded onDismiss={() => { setWarningsOpen(false); props.view.dismiss('warning'); }}/>
      </div>}</Show>
      <Show when={state().error} keyed>{(panel) => <StatusPanel id="fatal-error" panel={panel} danger onDismiss={() => props.view.dismiss('error')}/>}</Show>
      <div class="editor-workspace flex min-h-0 min-w-0 flex-1 overflow-hidden" data-activity-open={props.view.activity.open()}>
        {/* The container stays mounted when activity or other view state changes. */}
        <main id="spreadsheet" ref={(element) => { props.view.spreadsheet = element; }} class="editor-primary min-h-0 min-w-0 flex-1" aria-label={t('spreadsheetEditor')} tabindex={-1} aria-busy={state().status === 'pending'}/>
        <Show when={props.view.activity.open()}><ActivityPanel entries={props.view.activity.entries()} onClose={props.view.activity.toggle} presence={state().presence}
          canLocate={(entry) => Boolean(entry.sheetTarget) && !['pending', 'conflict', 'recovery'].includes(state().status)}
          onLocate={(entry) => { if (entry.sheetTarget) props.view.locate(entry.sheetTarget); }}/></Show>
      </div>
      <footer class="shrink-0 border-t desk-editor-header px-4 py-1.5 text-xs text-slate-600">{t('formulaResultsArePreviews')}</footer>
    </div>
  </>;
}
