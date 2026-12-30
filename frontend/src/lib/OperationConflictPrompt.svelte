<script lang="ts">
  import { conflictPolicyTooltip } from './conflictPolicy'
  import type {
    FileConflictResolution,
    FileOperationConflictSummary,
  } from './types'

  let {
    conflicts,
    prefix,
    id,
    allowOverwriteOlder = true,
    resolve,
  }: {
    conflicts: FileOperationConflictSummary | null | undefined
    prefix: 'copy' | 'move' | 'archive'
    id: string
    allowOverwriteOlder?: boolean
    resolve: (action: FileConflictResolution) => void
  } = $props()

  const count = (value: number | undefined) => value ?? 0
</script>

<section class="copy-prompt" data-testid={`${prefix}-conflicts-${id}`}>
  <strong>Name conflicts found</strong>
  <p>
    {count(conflicts?.overwriteable) === 1
      ? '1 file'
      : `${count(conflicts?.overwriteable)} files`} can be overwritten.
  </p>
  {#if allowOverwriteOlder && count(conflicts?.overwriteable) > 0}
    <p data-testid={`${prefix}-conflict-age-${id}`}>
      Of these, {count(conflicts?.sourceNewer)} would be replaced by a newer file
      and {count(conflicts?.sourceNotNewer)} by an older or same-age one.
    </p>
  {/if}
  <p>
    {count(conflicts?.incompatible)} incompatible items will be skipped.
  </p>
  {#if count(conflicts?.overwriteUnavailable) > 0}
    <p>
      {conflicts?.overwriteUnavailable === 1
        ? '1 SFTP file needs'
        : `${count(conflicts?.overwriteUnavailable)} SFTP files need`} the non-atomic
      overwrite on this server; otherwise skipped.
    </p>
  {/if}
  {#if count(conflicts?.unreadable) > 0}
    <p data-testid={`${prefix}-conflict-unreadable-${id}`}>
      {conflicts?.unreadable === 1
        ? '1 item'
        : `${count(conflicts?.unreadable)} items`} could not be read and will be reported.
    </p>
  {/if}
  {#if conflicts?.examples?.length}
    <ul>
      {#each conflicts.examples as issue}
        <li>{issue.target || issue.path}: {issue.message}</li>
      {/each}
    </ul>
  {/if}
  <div class="copy-prompt-actions">
    <button
      data-testid={`${prefix}-conflict-overwrite-${id}`}
      data-tooltip={conflictPolicyTooltip('overwrite')}
      onclick={() => resolve('overwrite')}>Overwrite all</button
    >
    {#if count(conflicts?.overwriteUnavailable) > 0}
      <button
        data-testid={`${prefix}-conflict-non-atomic-${id}`}
        data-tooltip="Also replace the SFTP files this server cannot replace in one step: the old file is renamed aside, the new one is put in place, then the old one is removed. For this operation only."
        onclick={() => resolve('overwrite-non-atomic')}
        >Overwrite all (non-atomic)</button
      >
    {/if}
    {#if allowOverwriteOlder}
      <button
        data-testid={`${prefix}-conflict-older-${id}`}
        data-tooltip={conflictPolicyTooltip('overwrite-older')}
        onclick={() => resolve('overwrite-older')}>Overwrite older</button
      >
    {/if}
    <button
      data-testid={`${prefix}-conflict-keep-both-${id}`}
      data-tooltip={conflictPolicyTooltip('keep-both')}
      onclick={() => resolve('keep-both')}>Keep both</button
    >
    <button
      data-testid={`${prefix}-conflict-skip-${id}`}
      data-tooltip={conflictPolicyTooltip('skip')}
      onclick={() => resolve('skip')}>Skip existing</button
    >
    <button
      data-testid={`${prefix}-conflict-cancel-${id}`}
      data-tooltip="Stop here. Nothing has been changed yet."
      onclick={() => resolve('cancel')}>Cancel</button
    >
  </div>
</section>
