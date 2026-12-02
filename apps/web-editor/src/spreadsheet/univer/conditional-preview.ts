import { InterceptorEffectEnum, type Injector } from '@univerjs/core';
import { IRenderManagerService } from '@univerjs/engine-render';
import { INTERCEPTOR_POINT, SheetInterceptorService } from '@univerjs/sheets';
import {
  ConditionalFormattingRuleModel, ConditionalFormattingService, ConditionalFormattingViewModel,
} from '@univerjs/sheets-conditional-formatting';
import { SheetSkeletonManagerService } from '@univerjs/sheets-ui';

export function bindConditionalPreview(injector: Injector) {
  const rules = injector.get(ConditionalFormattingRuleModel);
  const model = injector.get(ConditionalFormattingViewModel);
  const formatting = injector.get(ConditionalFormattingService);
  const renderers = injector.get(IRenderManagerService);
  const interceptor = injector.get(SheetInterceptorService).intercept(INTERCEPTOR_POINT.CELL_CONTENT, {
    effect: InterceptorEffectEnum.Style,
    priority: 10,
    handler(cell, context, next) {
      const result = formatting.composeStyle(context.unitId, context.subUnitId, context.row, context.col);
      if (!result) return next(cell);
      const base = typeof cell?.s === 'string' ? context.workbook.getStyles().get(cell.s) : cell?.s;
      return next({
        ...cell,
        ...(result.style && { s: { ...base, ...result.style } }),
        ...(result.dataBar && { dataBar: result.dataBar }),
        ...(result.iconSet && { iconSet: result.iconSet }),
        ...(result.isShowValue !== undefined && {
          fontRenderExtension: { ...cell?.fontRenderExtension, isSkip: !result.isShowValue },
        }),
      });
    },
  });

  const frames = new Map<string, number>();
  const invalidate = ({ unitId }: { unitId: string }) => {
    if (frames.has(unitId)) return;
    frames.set(unitId, requestAnimationFrame(() => {
      frames.delete(unitId);
      const renderer = renderers.getRenderUnitById(unitId);
      if (!renderer?.getInjector?.().has(SheetSkeletonManagerService)) return;
      const manager = renderer.with(SheetSkeletonManagerService);
      const viewport = manager.getCurrentSkeleton()?.rowColumnSegment;
      if (viewport && viewport.startRow >= 0 && viewport.startColumn >= 0) {
        manager.getCurrentSkeleton()?.resetRangeCache([viewport]);
      }
      manager.reCalculate();
      renderer.mainComponent?.makeDirty();
    }));
  };
  const changes = rules.$ruleChange.subscribe(invalidate);
  const recomputations = model.markDirty$.subscribe(invalidate);
  return {
    dispose() {
      interceptor.dispose();
      changes.unsubscribe();
      recomputations.unsubscribe();
      for (const frame of frames.values()) cancelAnimationFrame(frame);
    },
  };
}
