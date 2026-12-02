import { externalDataReadOnlyFeature } from '../contracts';
import { DocumentFileError, type DownloadedFile } from '../transport/document-files';
import { source } from '../i18n/index';
import { isWorksheetOperation } from '../contracts';
import type {
  CellEdit,
  RangeEdit,
  SelectionChange,
  ViewportChange,
  HistoryDirection,
  SheetObjects,
  WorkbookRange,
  WorkbookEvent,
  WorkbookOperation,
  WorkbookSnapshot,
  WorksheetOperation,
  RuleOperation,
  AddWorkbookImageOperation,
  WorkbookChartOperation,
  CreateTableOperation,
  CreatePivotOperation,
  ConfigurePivotOperation,
  RefreshPivotOperation,
  TableFilterOperation,
  TableManagementOperation,
} from '../contracts';
import type { SpreadsheetEngine } from '../spreadsheet-engine';
import { historyContentChanges } from '../spreadsheet/history-content';
import { toA1Range } from '../spreadsheet/a1';
import { parseCellAddress } from '../spreadsheet/a1';
import { WorkbookRequestError, type EventSubscription, type WorkbookClient } from '../transport/workbook-client';
import type { AppView } from '../ui/app-view';

export type SpreadsheetEngineFactory = (container: HTMLElement) => SpreadsheetEngine;

const maxRangeCells = 10_000;
const maxInitialCellsPerSheet = 100_000;
const maxInitialCellsPerWorkbook = 500_000;

export class WorkbookController {
  private revision = 0;
  private activitySequence = 0;
  private disposed = false;
  private navigationRequested = false;
  private recoveryRequired = false;
  private pendingWrites = 0;
  private exclusiveWritePending = false;
  private fileActionBusy = false;
  private saveQueue = Promise.resolve();
  private presenceTimer: number | undefined;
  private pendingSelection: SelectionChange | undefined;
  private currentSelection: SelectionChange | undefined;
  private eventSubscription: EventSubscription | undefined;
  private engine: SpreadsheetEngine | undefined;
  private snapshot: WorkbookSnapshot | undefined;
  private readonly loadedRanges = new Map<string, LoadedRectangle[]>();
  private readonly pendingRangeLoads = new Set<string>();
  private readonly validationTargets = new Map<string, Map<string, { sheet: string; source: LoadedRectangle }>>();
  private viewportTimer: number | undefined;
  private pendingViewport: ViewportChange | undefined;
  private latestViewport: ViewportChange | undefined;

  constructor(
    private readonly client: WorkbookClient,
    private readonly view: AppView,
    private readonly createEngine: SpreadsheetEngineFactory,
  ) {}

  async start(): Promise<void> {
    try {
      await this.client.connect();
      if (this.disposed) return;
      const snapshot = await this.client.getWorkbook();
      if (this.disposed) return;
      this.snapshot = snapshot;
      const { initialRanges, ranges, objects, confirmed } = await this.readWorkbookPreview(snapshot);
      if (this.disposed) return;
      if (confirmed && (confirmed.id !== snapshot.id || confirmed.revision !== snapshot.revision)) {
        this.requireRecovery(new Error('The workbook changed while loading.'));
        return;
      }
      this.revision = snapshot.revision;
      this.view.setWorkbookName(snapshot.name);
      const warnings = [...(snapshot.warnings ?? [])];
      if (objects.some((sheetObjects) => sheetObjects.truncated)) {
        warnings.push({
          feature: 'sheet-objects',
          message: 'Some images or charts were omitted because preview safety limits were reached.',
        });
      }
      this.view.showWarnings(warnings);
      this.setHistoryState(snapshot.canUndo, snapshot.canRedo);
      this.view.showRevision(
        initialRanges.truncated ? 'Ready with a bounded initial data window' : 'Ready',
        this.revision,
      );

      this.engine = this.createEngine(this.view.spreadsheet);
      this.engine.initialize(snapshot, ranges, objects);
      this.engine.onCellEdit((edit) => this.queueCellEdit(edit));
      this.engine.onRangeEdit((edit) => this.queueRangeEdit(edit));
      this.engine.onSelectionChange((selection) => this.queuePresence(selection));
      this.view.onLocate?.((target) => this.engine?.locateRange?.(target) ?? false);
      this.syncHistoryControls();
      this.engine.onOperation((operation, additional) => this.queueOperation(operation, additional));
      this.engine.onViewportChange((viewport) => this.queueViewportLoad(viewport));
      this.engine.onHistoryAction((direction) => this.queueHistoryAction(direction));
      for (const range of ranges) {
        this.recordLoadedRange(range);
      }
      this.subscribeToWorkbook(snapshot);
    } catch (error) {
      if (!this.disposed) this.view.showError(error, this.revision);
    }
  }

  async search(query: string) {
    if (!this.snapshot || !this.client.search || this.pendingWrites || this.exclusiveWritePending || this.recoveryRequired) throw new Error('Workbook is not ready');
    const result = await this.client.search(query);
    if (this.disposed || result.id !== this.snapshot.id || result.revision !== this.revision || this.pendingWrites || this.exclusiveWritePending || this.recoveryRequired) throw new Error('Search result is stale');
    return { truncated: result.truncated, items: result.hits.map((hit) => ({
      label: `${hit.sheet}!${hit.cell}`, text: hit.text,
      locate: () => {
        if (this.snapshot?.id !== result.id || this.revision !== result.revision) return;
        this.view.locate({ sheet: hit.sheet, range: hit.cell });
      },
    })) };
  }

  printCheckpoint(): { id: string; revision: number; name: string } | undefined {
    const snapshot = this.snapshot;
    if (!snapshot || this.shouldWarnBeforeUnload() || this.disposed || this.recoveryRequired) return undefined;
    return { id: snapshot.id, revision: snapshot.revision, name: snapshot.name };
  }

  ruleTarget() {
    const sheets = this.snapshot?.sheets ?? [];
    const selection = this.currentSelection;
    return {
      sheets,
      sheet: selection && sheets.includes(selection.sheet) ? selection.sheet : sheets[0] ?? '',
      range: selection?.range ?? 'A1',
    };
  }

  async readRules(sheet: string, range: string) {
    return (await this.readRangeAtRevision(sheet, range)).data;
  }

  async readRangeAtRevision(sheet: string, range: string) {
    const snapshot = this.snapshot;
    if (!snapshot || this.exclusiveWritePending || this.pendingWrites || this.recoveryRequired) throw new Error(source('finishRuleWork'));
    const data = await this.client.readRange(sheet, range);
    const confirmed = await this.client.getWorkbook();
    if (this.disposed || this.recoveryRequired || this.exclusiveWritePending || this.pendingWrites ||
      this.snapshot?.id !== confirmed.id || this.revision !== confirmed.revision || confirmed.revision !== snapshot.revision) {
      throw new Error(source('ruleSnapshotChanged'));
    }
    return { data, revision: confirmed.revision };
  }

  async readPivot(sheet: string) {
    const snapshot = this.snapshot;
    if (!snapshot || this.exclusiveWritePending || this.pendingWrites || this.recoveryRequired) throw new Error(source('finishRuleWork'));
    const report = await this.client.readPivot(sheet);
    if (this.disposed || this.recoveryRequired || this.exclusiveWritePending || this.pendingWrites ||
      this.snapshot?.id !== report.id || snapshot.id !== report.id || this.revision !== report.revision || snapshot.revision !== report.revision) {
      throw new Error(source('ruleSnapshotChanged'));
    }
    return report;
  }

  async readChartSources(sheet: string) {
    const revision = this.revision;
    const documentId = this.snapshot?.id;
    if (!documentId || this.exclusiveWritePending || this.pendingWrites || this.recoveryRequired) throw new Error(source('finishRuleWork'));
    const [objects, confirmed] = await Promise.all([this.client.readSheetObjects(sheet), this.client.getWorkbook()]);
    if (this.disposed || this.recoveryRequired || this.exclusiveWritePending || this.pendingWrites ||
      this.snapshot?.id !== documentId || this.revision !== revision || confirmed.id !== documentId || confirmed.revision !== revision) {
      throw new Error(source('ruleSnapshotChanged'));
    }
    return { charts: objects.charts ?? [], revision };
  }

  async writeWorkbookFeature(operation: RuleOperation | CreateTableOperation | TableFilterOperation | TableManagementOperation | CreatePivotOperation | RefreshPivotOperation | ConfigurePivotOperation | AddWorkbookImageOperation | WorkbookChartOperation, expectedRevision?: number): Promise<void> {
    if (this.disposed || this.recoveryRequired || this.exclusiveWritePending || this.pendingWrites ||
      this.fileActionBusy || !this.snapshot || !this.engine) throw new Error(source('finishRuleWork'));
    await this.engine.finishEditing?.();
    if (this.disposed || this.recoveryRequired || this.exclusiveWritePending || this.pendingWrites || this.fileActionBusy) {
      throw new Error(source('finishRuleWork'));
    }
    if (expectedRevision !== undefined && this.revision !== expectedRevision) throw new Error(source('ruleSnapshotChanged'));
    this.exclusiveWritePending = true;
    this.engine.setHistoryBusy?.(true);
    this.syncHistoryControls();
    this.view.clearError();
    const drawing = operation.type === 'add_image' || operation.type === 'add_chart' || operation.type === 'set_chart_series';
    const savingMessage = operation.type === 'add_image' ? 'workbookPictureSaving' : drawing ? 'workbookChartSaving'
      : 'tableName' in operation ? 'workbookTableSaving' : 'savingWorkbookRule';
    this.view.showRevision(source(savingMessage), this.revision, 'pending');
    let accepted = false;
    try {
      const result = await this.client.applyOperations(this.revision, [operation]);
      accepted = true;
      if (!await this.refreshWorksheetPreview(result.workbook, operation.type === 'create_pivot' ? operation.pivot.outputSheet : operation.type === 'refresh_pivot' || operation.type === 'configure_pivot' || drawing ? operation.sheet : undefined)) throw new Error(source('ruleSaveRefreshFailed'));
      this.view.showRevision('Saved', this.revision, 'success');
    } catch (error) {
      if (!accepted && error instanceof WorkbookRequestError && error.status === 400) {
        this.view.showRevision('Ready', this.revision);
      } else {
        this.requireRecovery(error);
      }
      throw error;
    } finally {
      this.exclusiveWritePending = false;
      this.engine.setHistoryBusy?.(this.recoveryRequired);
      this.syncHistoryControls();
      if (this.pendingViewport && !this.recoveryRequired) this.queueViewportLoad(this.pendingViewport);
    }
  }

  async save(): Promise<boolean> {
    if (this.snapshot?.warnings?.some(warning => warning.feature === externalDataReadOnlyFeature)) return false;
    return Boolean(await this.fileAction(false));
  }

  async download(): Promise<DownloadedFile | undefined> {
    const result = await this.fileAction(true);
    return result && typeof result === 'object' ? result : undefined;
  }

  private async fileAction(download: boolean): Promise<DownloadedFile | boolean> {
    if (this.disposed || this.recoveryRequired || this.exclusiveWritePending || this.fileActionBusy || !this.engine || !this.snapshot) return false;
    this.fileActionBusy = true;
    this.view.setFileBusy?.(true);
    this.syncHistoryControls();
    try {
      await this.engine.finishEditing?.();
      this.engine.setHistoryBusy?.(true);
      let queue: Promise<void>;
      do { queue = this.saveQueue; await queue; } while (queue !== this.saveQueue);
      if (this.recoveryRequired || this.disposed || this.pendingWrites) return false;
      const checkpoint = { ...this.snapshot };
      if (!this.client.confirmSave) throw new Error('Save confirmation is unavailable in this host.');
      this.view.showRevision(source('checkingSave'), this.revision, 'pending');
      await this.client.confirmSave(checkpoint);
      if (this.recoveryRequired || this.disposed || checkpoint.id !== this.snapshot?.id || checkpoint.revision !== this.revision || this.pendingWrites) throw new DocumentFileError('document revision conflict during save confirmation', 409);
      let file: DownloadedFile | undefined;
      if (download) {
        if (!this.client.download) throw new Error(source('browserDownloadOnly'));
        this.view.showRevision(source('preparingDownload'), this.revision, 'pending');
        file = await this.client.download(checkpoint);
        if (this.recoveryRequired || this.disposed || checkpoint.id !== this.snapshot?.id || checkpoint.revision !== this.revision || this.pendingWrites) throw new DocumentFileError('document revision conflict during download', 409);
      }
      this.view.clearError?.();
      this.view.showRevision('Saved', this.revision, 'success');
      return file ?? true;
    } catch (error) {
      if (!this.disposed) {
        if (error instanceof DocumentFileError && error.status === 409) this.requireRecovery(error);
        else this.view.showError(error, this.revision);
      }
      return false;
    } finally {
      this.fileActionBusy = false;
      if (!this.disposed) this.engine?.setHistoryBusy?.(this.recoveryRequired || this.exclusiveWritePending);
      this.view.setFileBusy?.(false);
      this.syncHistoryControls();
    }
  }

  private async readWorkbookPreview(snapshot: WorkbookSnapshot) {
    const initialRanges = planInitialRanges(snapshot);
    const ranges: WorkbookRange[] = [];
    const objects: SheetObjects[] = [];
    for (const ref of initialRanges.refs) {
      ranges.push(await this.client.readRange(ref.sheet, ref.range));
      if (this.disposed) return { initialRanges, ranges, objects };
    }
    for (const sheet of snapshot.sheets) {
      objects.push(await this.client.readSheetObjects(sheet));
      if (this.disposed) return { initialRanges, ranges, objects };
    }
    const confirmed = await this.client.getWorkbook();
    return { initialRanges, ranges, objects, confirmed };
  }

  private subscribeToWorkbook(snapshot: WorkbookSnapshot): void {
    this.eventSubscription?.close();
    this.eventSubscription = this.client.subscribe((event) => this.handleWorkbookEvent(event), snapshot);
    this.eventSubscription.onerror = () => {
      this.requireRecovery(new Error('The live connection was interrupted.'));
    };
  }

  private queueHistoryAction(direction: HistoryDirection): void {
    if (this.recoveryRequired || this.disposed || this.exclusiveWritePending || this.fileActionBusy || this.pendingWrites > 0) return;
    const available = direction === 'undo' ? this.snapshot?.canUndo : this.snapshot?.canRedo;
    if (!available) {
      this.view.showRevision(direction === 'undo' ? 'Nothing to undo' : 'Nothing to redo', this.revision);
      return;
    }
    this.exclusiveWritePending = true;
    this.engine?.setHistoryBusy?.(true);
    this.syncHistoryControls();
    this.saveQueue = this.saveQueue.then(async () => {
      if (this.recoveryRequired || this.disposed) return;
      this.view.showRevision(direction === 'undo' ? 'Undoing change…' : 'Redoing change…', this.revision, 'pending');
      try {
        const previous = this.snapshot;
        // Bound the extra comparison reads. Larger previews use the existing replacement path.
        const compare = previous && this.engine?.applyHistoryCells && previous.sheetDimensions.reduce(
          (count, sheet) => count + Math.max(1, sheet.rows) * Math.max(1, sheet.columns), 0,
        ) <= maxRangeCells;
        const before = compare ? await this.readWorkbookPreview(previous).catch(() => undefined) : undefined;
        if (this.recoveryRequired || this.disposed) return;
        const response = await this.client.restoreHistory(this.revision, direction);
        if (this.recoveryRequired || this.disposed) return;
        const snapshot = response.workbook;
        const { ranges, objects, confirmed } = await this.readWorkbookPreview(snapshot);
        if (this.recoveryRequired || this.disposed) return;
        if (confirmed?.id !== snapshot.id || confirmed.revision !== snapshot.revision) {
          throw new Error('The workbook changed while loading.');
        }
        this.revision = snapshot.revision;
        this.snapshot = snapshot;
        const changes = before && previous && before.confirmed?.id === previous.id &&
          before.confirmed.revision === previous.revision && !before.initialRanges.truncated
          ? historyContentChanges({ snapshot: previous, ...before }, { snapshot, ranges, objects })
          : undefined;
        if (!changes || !this.engine?.applyHistoryCells?.(changes)) {
          this.loadedRanges.clear();
          this.validationTargets.clear();
          for (const range of ranges) this.recordLoadedRange(range);
          this.engine?.replaceWorkbook(snapshot, ranges, objects);
        }
        this.subscribeToWorkbook(snapshot);
        this.view.showRevision('Saved', this.revision, 'success');
      } catch (error) {
        this.requireRecovery(error);
      } finally {
        this.exclusiveWritePending = false;
        this.engine?.setHistoryBusy?.(this.recoveryRequired);
        this.syncHistoryControls();
        if (this.pendingViewport && !this.recoveryRequired) this.queueViewportLoad(this.pendingViewport);
      }
    });
  }

  dispose(): void {
    if (this.disposed) return;
    this.disposed = true;
    window.clearTimeout(this.presenceTimer);
    window.clearTimeout(this.viewportTimer);
    this.eventSubscription?.close();
    this.engine?.dispose();
    this.view.dispose();
  }

  shouldWarnBeforeUnload(): boolean {
    return this.pendingWrites > 0 || this.exclusiveWritePending || this.fileActionBusy || (this.recoveryRequired && !this.navigationRequested);
  }

  private queueCellEdit(edit: CellEdit): void {
    const operation: WorkbookOperation = edit.formula
      ? { type: 'set_formula', sheet: edit.sheet, cell: edit.cell, formula: edit.formula }
      : { type: 'set_cell', sheet: edit.sheet, cell: edit.cell, value: edit.value };
    this.queueOperation(operation, [], edit.validationChoice === true);
  }

  private queueRangeEdit(edit: RangeEdit): void {
    this.queueOperation({
      type: 'paste_range',
      sheet: edit.sheet,
      range: edit.range,
      cells: edit.cells,
    });
  }

  private queueOperation(operation: WorkbookOperation, additional: WorkbookOperation[] = [], validationChoice = false): void {
    if (isWorksheetOperation(operation)) {
      this.queueWorksheetChange(operation);
      return;
    }
    if (this.recoveryRequired || this.disposed || this.exclusiveWritePending) return;
    this.pendingWrites++;
    this.syncHistoryControls();
    const target = operationTarget(operation);
    const activityId = `local:${++this.activitySequence}`;
    const location = `${operation.sheet}!${target}`;
    const sheetTarget = 'cell' in operation || 'range' in operation ? { sheet: operation.sheet, range: target } : undefined;
    const singleCell = !additional.length && (operation.type === 'set_cell' || operation.type === 'set_formula') ? operation.cell : undefined;
    this.saveQueue = this.saveQueue.then(async () => {
      if (this.recoveryRequired || this.disposed) { this.pendingWrites--; return; }
      if (validationChoice) this.view.clearError();
      else if (singleCell) this.view.clearValidationError();
      this.view.recordActivity?.({ id: activityId, actor: 'human', state: 'pending', title: operation.type === 'set_format' ? '선택 범위 서식 변경' : '문서 변경', location });
      this.view.showRevision(`Saving ${operation.sheet}!${target}…`, this.revision, 'pending');
      const revision = this.revision;
      try {
        const response = await this.client.applyOperations(revision, [operation, ...additional]);
        if (this.recoveryRequired || this.disposed) return;
        this.revision = response.workbook.revision;
        this.snapshot = response.workbook;
        for (const changed of [operation, ...additional]) {
          this.invalidateValidationTargets(changed.sheet, 'cell' in changed ? changed.cell : 'range' in changed ? changed.range : undefined);
        }
        this.setHistoryState(response.workbook.canUndo, response.workbook.canRedo);
        if (operation.type === 'insert_rows' || operation.type === 'delete_rows' || operation.type === 'insert_columns' || operation.type === 'delete_columns') {
          this.loadedRanges.delete(operation.sheet);
        }
        this.view.recordActivity?.({ id: activityId, actor: 'human', state: 'committed', title: operation.type === 'set_format' ? '선택 범위 서식 저장' : '문서 변경 저장', location, sheetTarget, revision: this.revision });
        this.view.showRevision('Saved', this.revision, 'success');
      } catch (error) {
        if (singleCell && error instanceof WorkbookRequestError && error.status === 400 &&
          (validationChoice || error.code === 'data_validation_rejected')) {
          try {
            if (await this.reconcileRejectedCell(operation.sheet, singleCell, revision)) {
              this.view.recordActivity?.({ id: activityId, actor: 'human', state: 'failed', title: source('operationFailed'), location });
              if (error.code === 'data_validation_rejected') this.view.showValidationError(location, error, revision);
              else this.view.showError(error, revision);
              return;
            }
          } catch (checkpointError) {
            this.requireRecovery(checkpointError);
            return;
          }
        }
        this.requireRecovery(error);
      } finally {
        this.pendingWrites--;
        this.syncHistoryControls();
      }
    });
    this.saveQueue = this.saveQueue.catch(() => undefined);
  }

  private async reconcileRejectedCell(sheet: string, address: string, revision: number): Promise<boolean> {
    const snapshot = this.snapshot;
    if (!snapshot || !this.client.confirmSave || this.pendingWrites !== 1 || this.disposed || this.recoveryRequired) return false;
    const stored = await this.client.readRange(sheet, address);
    // Save confirmation checks the revision and on-disk hash, including an
    // external edit which has not reached this session or its live event feed.
    await this.client.confirmSave({ id: snapshot.id, name: snapshot.name, revision });
    if (this.disposed || this.recoveryRequired || this.pendingWrites !== 1 || this.revision !== revision ||
      this.snapshot?.id !== snapshot.id) return false;
    const cell = stored.rows[0]?.[0];
    if (stored.sheet !== sheet || stored.ref !== address || stored.rows.length !== 1 ||
      stored.rows[0]?.length !== 1 || cell?.address !== address) return false;
    return this.engine?.restoreRejectedCell?.(sheet, cell) === true;
  }

  private queueWorksheetChange(operation: WorksheetOperation): void {
    if (this.recoveryRequired || this.disposed || this.exclusiveWritePending || this.fileActionBusy) return;
    this.exclusiveWritePending = true;
    this.engine?.setHistoryBusy?.(true);
    this.syncHistoryControls();
    window.clearTimeout(this.presenceTimer);
    this.pendingSelection = undefined;
    this.view.clearError();
    this.view.showRevision(source('worksheetSaving'), this.revision, 'pending');
    this.saveQueue = this.saveQueue.then(async () => {
      let writeAccepted = false;
      try {
        if (this.disposed || this.recoveryRequired) return;
        const response = await this.client.applyOperations(this.revision, [operation]);
        writeAccepted = true;
        if (this.disposed || this.recoveryRequired) return;
        const sheet = operation.type === 'rename_sheet' ? operation.newName : operation.sheet;
        if (!await this.refreshWorksheetPreview(response.workbook, operation.type === 'delete_sheet' ? undefined : sheet)) return;
        this.view.showRevision('Saved', this.revision, 'success');
      } catch (error) {
        if (!writeAccepted && error instanceof WorkbookRequestError && error.status === 400) {
          try {
            const checkpoint = await this.client.getWorkbook();
            if (this.disposed || this.recoveryRequired) return;
            if (checkpoint.id !== this.snapshot?.id || checkpoint.revision !== this.revision) {
              throw new Error('The workbook changed while loading.');
            }
            // The engine's inline rename can leave its typed label in the DOM
            // even when the model mutation was canceled. Restore the saved preview.
            if (await this.refreshWorksheetPreview(checkpoint)) {
              this.view.showError(new Error(error.message.replace(/^operation \d+: /, '')), this.revision);
            }
          } catch (refreshError) {
            this.requireRecovery(refreshError);
          }
        } else {
          this.requireRecovery(error);
        }
      } finally {
        this.exclusiveWritePending = false;
        this.engine?.setHistoryBusy?.(this.recoveryRequired);
        this.syncHistoryControls();
        if (this.pendingViewport && !this.recoveryRequired) this.queueViewportLoad(this.pendingViewport);
      }
    });
  }

  private async refreshWorksheetPreview(snapshot: WorkbookSnapshot, selectedSheet?: string): Promise<boolean> {
    const { ranges, objects, confirmed } = await this.readWorkbookPreview(snapshot);
    if (this.disposed || this.recoveryRequired) return false;
    if (confirmed?.id !== snapshot.id || confirmed.revision !== snapshot.revision) {
      throw new Error('The workbook changed while loading.');
    }
    this.revision = snapshot.revision;
    this.snapshot = snapshot;
    this.loadedRanges.clear();
    this.validationTargets.clear();
    for (const range of ranges) this.recordLoadedRange(range);
    this.engine?.replaceWorkbook(snapshot, ranges, objects);
    if (selectedSheet) this.engine?.locateRange?.({ sheet: selectedSheet, range: 'A1', state: 'selecting' });
    this.subscribeToWorkbook(confirmed);
    return true;
  }

  private queueViewportLoad(viewport: ViewportChange): void {
    this.latestViewport = viewport;
    this.pendingViewport = viewport;
    window.clearTimeout(this.viewportTimer);
    this.viewportTimer = window.setTimeout(() => {
      const next = this.pendingViewport;
      this.pendingViewport = undefined;
      if (next) {
        void this.loadViewport(next);
      }
    }, 80);
  }

  private async loadViewport(viewport: ViewportChange): Promise<void> {
    if (this.recoveryRequired || this.disposed || this.exclusiveWritePending) return;
    const snapshot = this.snapshot;
    const dimensions = snapshot?.sheetDimensions.find((candidate) => candidate.name === viewport.sheet);
    if (!snapshot || !dimensions) {
      return;
    }
    const rectangle = planViewportRectangle(viewport, dimensions.rows, dimensions.columns);
    if (!rectangle || this.isRangeLoaded(viewport.sheet, rectangle)) {
      return;
    }
    const ref = toA1Range(rectangle.startRow, rectangle.startColumn, rectangle.endRow, rectangle.endColumn);
    const key = `${snapshot.revision}:${viewport.sheet}!${ref}`;
    if (this.pendingRangeLoads.has(key)) {
      return;
    }
    this.pendingRangeLoads.add(key);
    try {
      const range = await this.client.readRange(viewport.sheet, ref);
      if (this.recoveryRequired || this.disposed || this.exclusiveWritePending || this.snapshot?.revision !== snapshot.revision) return;
      this.engine?.applyRange(range);
      this.recordLoadedRange(range);
      this.view.showRevision(`Loaded ${viewport.sheet}!${ref}`, this.revision);
    } catch (error) {
      if (!this.recoveryRequired) this.view.showError(error, this.revision);
    } finally {
      this.pendingRangeLoads.delete(key);
    }
  }

  private recordLoadedRange(range: WorkbookRange): void {
    const rectangles = this.loadedRanges.get(range.sheet) ?? [];
    rectangles.push(rectangleFromA1(range.ref));
    this.loadedRanges.set(range.sheet, rectangles);
    for (const validation of range.validations ?? []) {
      const list = validation.namedList ?? validation.rangeList;
      if (!list) continue;
      const sources = this.validationTargets.get(list.sheet) ?? new Map();
      const source = rectangleFromA1(list.range.replaceAll('$', ''));
      sources.set(`${list.range}!${range.sheet}`, { sheet: range.sheet, source });
      this.validationTargets.set(list.sheet, sources);
    }
  }

  private invalidateValidationTargets(source: string, address?: string): void {
    const targets = this.validationTargets.get(source);
    if (!targets) return;
    const changed = address && rectangleFromA1(address);
    const visible = this.latestViewport;
    let refreshVisible = false;
    for (const target of targets.values()) {
      const bounds = target.source;
      if (changed && (changed.endRow < bounds.startRow || changed.startRow > bounds.endRow ||
        changed.endColumn < bounds.startColumn || changed.startColumn > bounds.endColumn)) continue;
      this.loadedRanges.delete(target.sheet);
      refreshVisible ||= visible?.sheet === target.sheet;
    }
    if (visible && refreshVisible) this.queueViewportLoad(visible);
  }

  private isRangeLoaded(sheet: string, target: LoadedRectangle): boolean {
    return (this.loadedRanges.get(sheet) ?? []).some((loaded) =>
      loaded.startRow <= target.startRow && loaded.endRow >= target.endRow &&
      loaded.startColumn <= target.startColumn && loaded.endColumn >= target.endColumn,
    );
  }

  private queuePresence(selection: SelectionChange): void {
    if (this.recoveryRequired || this.disposed) return;
    this.currentSelection = selection;
    this.pendingSelection = selection;
    window.clearTimeout(this.presenceTimer);
    this.presenceTimer = window.setTimeout(() => {
      const next = this.pendingSelection;
      this.pendingSelection = undefined;
      if (next) {
        void this.client.updatePresence(next).catch((error) => {
          if (!this.recoveryRequired) this.view.showError(error, this.revision);
        });
      }
    }, 80);
  }

  private handleWorkbookEvent(event: WorkbookEvent): void {
    if (this.recoveryRequired || this.disposed) return;
    if (event.type === 'workbook.reload' && event.state === 'resync') {
      this.requireRecovery(new Error('Live event history is incomplete or the server restarted.'));
      return;
    }
    // Reconnect from the confirmed history checkpoint after replacing the preview.
    if (this.exclusiveWritePending) return;
    const commitsWorkbook = event.type !== 'presence.update' && event.type !== 'cell.typing';
    if (commitsWorkbook && event.type !== 'workbook.reload' && event.revision > this.revision && (event.actor === 'ai' || this.pendingWrites === 0)) {
      const target = 'cell' in event ? event.cell : 'range' in event ? event.range : `${event.index}:${event.index + event.count - 1}`;
      this.view.recordActivity?.({ id: `event:${event.sequence}`, actor: event.actor === 'ai' ? 'ai' : 'human', state: 'committed', title: event.type === 'range.format' ? '범위 서식 저장' : '문서 변경 저장', location: `${event.sheet}!${target}`,
        sheetTarget: 'cell' in event || 'range' in event ? { sheet: event.sheet, range: target } : undefined, revision: event.revision });
    }

    if (event.actor !== 'ai') {
      if (!commitsWorkbook || event.revision <= this.revision || this.pendingWrites > 0) return;
      if (event.type === 'workbook.reload') {
        this.recoveryRequired = true;
        this.navigationRequested = true;
        window.location.reload();
        return;
      }
      this.updateRevision(event.revision);
      if (event.canUndo !== undefined && event.canRedo !== undefined) {
        this.setHistoryState(event.canUndo, event.canRedo);
      }
      this.engine?.applyRemoteEvent(event);
      if ('sheet' in event) this.invalidateValidationTargets(event.sheet, 'cell' in event ? event.cell : 'range' in event ? event.range : undefined);
      this.view.showRevision('Remote change saved', this.revision, 'success');
      return;
    }
    if (this.pendingWrites > 0 && commitsWorkbook) {
      this.requireRecovery(new Error('The workbook changed while local edits were pending.'));
      return;
    }
    if (event.type === 'workbook.reload') {
      this.recoveryRequired = true;
      this.navigationRequested = true;
      window.location.reload();
      return;
    }
    if (event.revision > this.revision && commitsWorkbook) {
      this.updateRevision(event.revision);
    }
    if (commitsWorkbook && event.canUndo !== undefined && event.canRedo !== undefined) {
      this.setHistoryState(event.canUndo, event.canRedo);
    }
    this.engine?.applyRemoteEvent(event);
    if (commitsWorkbook && 'sheet' in event) this.invalidateValidationTargets(event.sheet, 'cell' in event ? event.cell : 'range' in event ? event.range : undefined);
    this.view.showAIPresence(event, this.revision);
  }

  private updateRevision(revision: number): void {
    this.revision = revision;
    if (this.snapshot) {
      this.snapshot = { ...this.snapshot, revision };
    }
  }

  private setHistoryState(canUndo: boolean, canRedo: boolean): void {
    if (this.snapshot) {
      this.snapshot = { ...this.snapshot, canUndo, canRedo };
    }
    this.syncHistoryControls();
  }

  private syncHistoryControls(): void {
    const ready = !this.recoveryRequired && !this.exclusiveWritePending && !this.fileActionBusy && this.pendingWrites === 0;
    this.engine?.setHistoryState?.(ready && Boolean(this.snapshot?.canUndo), ready && Boolean(this.snapshot?.canRedo));
  }

  private requireRecovery(error: unknown): void {
    if (this.recoveryRequired || this.disposed) return;
    this.recoveryRequired = true;
    this.syncHistoryControls();
    window.clearTimeout(this.presenceTimer);
    window.clearTimeout(this.viewportTimer);
    this.eventSubscription?.close();
    const reason = error instanceof Error ? error.message : String(error);
    this.view.showRecovery(reason, this.revision);
    // Reconcile only by reading. Never retry a write with a newer base revision.
    void this.client.getWorkbook().then((snapshot) => {
      this.view.showRecovery(`${reason} The server currently reports revision ${snapshot.revision}.`, snapshot.revision);
    }).catch(() => {
      this.view.showRecovery(`${reason} The saved state could not be checked; reconnect before reloading.`, this.revision);
    });
  }
}

interface LoadedRectangle {
  startRow: number;
  startColumn: number;
  endRow: number;
  endColumn: number;
}

function operationTarget(operation: Exclude<WorkbookOperation, WorksheetOperation>): string {
  if ('range' in operation) {
    return operation.range;
  }
  if ('cell' in operation) {
    return operation.cell;
  }
  if ('tableName' in operation) return operation.tableName;
  if (operation.type === 'refresh_pivot' || operation.type === 'configure_pivot') return 'A1';
  return `${operation.index}:${operation.index + operation.count - 1}`;
}

function rectangleFromA1(ref: string): LoadedRectangle {
  const [start = 'A1', end = start] = ref.split(':');
  const first = parseCellAddress(start);
  const last = parseCellAddress(end);
  return { startRow: first.row, startColumn: first.column, endRow: last.row, endColumn: last.column };
}

function planViewportRectangle(viewport: ViewportChange, rows: number, columns: number): LoadedRectangle | undefined {
  if (rows < 1 || columns < 1) {
    return undefined;
  }
  const tileRows = 200;
  const tileColumns = 50;
  const startRow = Math.floor(Math.max(0, viewport.row) / tileRows) * tileRows;
  const startColumn = Math.floor(Math.max(0, viewport.column) / tileColumns) * tileColumns;
  return {
    startRow,
    startColumn,
    endRow: Math.min(rows - 1, startRow + tileRows - 1),
    endColumn: Math.min(columns - 1, startColumn + tileColumns - 1),
  };
}

export function planInitialRanges(snapshot: WorkbookSnapshot): {
  refs: Array<{ sheet: string; range: string }>;
  truncated: boolean;
} {
  const refs: Array<{ sheet: string; range: string }> = [];
  let workbookRemaining = maxInitialCellsPerWorkbook;
  let truncated = false;

  for (const sheet of snapshot.sheets) {
    const dimensions = snapshot.sheetDimensions.find((candidate) => candidate.name === sheet);
    const rows = Math.max(1, dimensions?.rows ?? 200);
    const columns = Math.max(1, dimensions?.columns ?? 50);
    let sheetRemaining = Math.min(maxInitialCellsPerSheet, workbookRemaining);
    let loadedCells = 0;
    let loadedForSheet = false;

    for (let startColumn = 0; startColumn < columns && sheetRemaining > 0; startColumn += maxRangeCells) {
      const width = Math.min(columns - startColumn, maxRangeCells);
      const rowsPerRequest = Math.max(1, Math.floor(maxRangeCells / width));
      for (let startRow = 0; startRow < rows && sheetRemaining > 0; startRow += rowsPerRequest) {
        const height = Math.min(rows - startRow, rowsPerRequest, Math.floor(sheetRemaining / width));
        if (height < 1) {
          break;
        }
        refs.push({
          sheet,
          range: toA1Range(
            startRow,
            startColumn,
            startRow + height - 1,
            startColumn + width - 1,
          ),
        });
        const loaded = height * width;
        loadedCells += loaded;
        sheetRemaining -= loaded;
        workbookRemaining -= loaded;
        loadedForSheet = true;
      }
    }
    if (!loadedForSheet) {
      refs.push({ sheet, range: 'A1' });
    }
    if (loadedCells < rows * columns) {
      truncated = true;
    }
  }

  return { refs, truncated };
}
