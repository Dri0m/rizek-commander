<script lang="ts">
  import { FILE_THUMBNAIL_SIZES, type FileThumbnailSize } from '../filePanelDom'

  let {
    size,
    onSizeChange,
  }: {
    size: FileThumbnailSize
    onSizeChange?: (size: FileThumbnailSize) => void
  } = $props()

  const index = $derived(FILE_THUMBNAIL_SIZES.indexOf(size))
</script>

<div class="thumbnail-size-controls" role="group" aria-label="Thumbnail size">
  <button
    type="button"
    aria-label="Decrease thumbnail size"
    title="Decrease thumbnail size"
    disabled={index === 0}
    onkeydown={(event) => event.stopPropagation()}
    onclick={() => onSizeChange?.(FILE_THUMBNAIL_SIZES[index - 1])}>−</button
  >
  <button
    type="button"
    aria-label="Increase thumbnail size"
    title="Increase thumbnail size"
    disabled={index === FILE_THUMBNAIL_SIZES.length - 1}
    onkeydown={(event) => event.stopPropagation()}
    onclick={() => onSizeChange?.(FILE_THUMBNAIL_SIZES[index + 1])}>+</button
  >
</div>

<style>
  .thumbnail-size-controls {
    position: absolute;
    right: 2px;
    bottom: 2px;
    display: flex;
    gap: 2px;
  }

  button {
    width: 24px;
    height: 24px;
    padding: 0;
    border: 1px solid var(--rz-border-data);
    background: var(--rz-surface-chrome);
    color: var(--rz-text-primary);
    font-size: 18px;
    line-height: 20px;
  }

  button:disabled {
    color: var(--rz-border-data);
  }
</style>
