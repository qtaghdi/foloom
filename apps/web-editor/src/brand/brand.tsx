import symbol from '../../../../docs/brand/foloom-symbol.svg?raw';
import wordmark from '../../../../docs/brand/foloom-wordmark.svg?raw';

export function FoloomBrand(props: { symbolOnly?: boolean; large?: boolean }) {
  return (
    <span role="img" aria-label="폴룸 Foloom" class="inline-flex shrink-0 items-center">
      <span
        class={props.large ? 'block size-20 [&>svg]:size-full' : props.symbolOnly ? 'block size-8 [&>svg]:size-full' : 'block h-8 w-[122px] [&>svg]:size-full'}
        aria-hidden="true"
        innerHTML={props.symbolOnly || props.large ? symbol : wordmark}
      />
    </span>
  );
}
