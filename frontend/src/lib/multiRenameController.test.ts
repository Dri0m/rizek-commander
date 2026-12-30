import { describe, expect, it, vi } from 'vitest'
import { createMultiRenameController } from './multiRenameController'
import { createAuditLogWindow, createMultiRenameWindow } from './windowState'
import type {
  AppWindowState,
  FileEntry,
  MultiRenameOptions,
  MultiRenamePreferencesResult,
  MultiRenameSnapshot,
  MultiRenameWindowState,
} from './types'

const renameOptions: MultiRenameOptions = {
  nameMask: '[N]',
  extensionMask: '[E]',
  replacement: {
    enabled: false,
    find: '',
    replace: '',
    regularExpression: false,
    caseSensitive: true,
    replaceAll: true,
    scope: 'name',
  },
  nameCase: 'none',
  extensionCase: 'none',
  counter: { start: 1, step: 1, padding: 1, perParent: false },
}

describe('multi rename controller', () => {
  it('initializes a backend-owned preview with last-used preferences', async () => {
    const harness = createHarness()
    const lastUsed = { ...renameOptions, nameMask: '[P]-[N]' }
    harness.apis.loadMultiRenamePreferences.mockResolvedValue(
      preferences(lastUsed),
    )
    harness.apis.createMultiRenameSession.mockResolvedValue(
      snapshot({ revision: 1 }),
    )

    await harness.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })

    expect(harness.apis.createMultiRenameSession).toHaveBeenCalledWith({
      entries: [entry('/work/a.txt')],
      options: lastUsed,
    })
    expect(harness.window()).toEqual(
      expect.objectContaining({
        phase: 'setup',
        sessionId: 'multi-rename-1',
        options: lastUsed,
      }),
    )
  })

  it('does not allow an older live preview to overwrite a newer draft', async () => {
    const harness = createHarness()
    harness.apis.createMultiRenameSession.mockResolvedValue(snapshot())
    await harness.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })
    const first = deferred<MultiRenameSnapshot>()
    const second = deferred<MultiRenameSnapshot>()
    harness.apis.updateMultiRenamePreview
      .mockReturnValueOnce(first.promise)
      .mockReturnValueOnce(second.promise)

    const firstCall = harness.controller.updateOptions('multi-rename-1', {
      nameMask: 'first-[N]',
    })
    await vi.waitFor(() =>
      expect(harness.apis.updateMultiRenamePreview).toHaveBeenCalledTimes(1),
    )
    const secondCall = harness.controller.updateOptions('multi-rename-1', {
      nameMask: 'second-[N]',
    })
    await vi.waitFor(() =>
      expect(harness.apis.updateMultiRenamePreview).toHaveBeenCalledTimes(2),
    )
    second.resolve(
      snapshot({
        revision: 3,
        preview: preview('second-a.txt'),
      }),
    )
    await secondCall
    first.resolve(snapshot({ revision: 2, preview: preview('first-a.txt') }))
    await firstCall

    expect(harness.window()?.options.nameMask).toBe('second-[N]')
    expect(harness.window()?.snapshot?.revision).toBe(3)
    expect(harness.window()?.snapshot?.preview.rows[0]?.newName).toBe(
      'second-a.txt',
    )
  })

  it('debounces rapid option edits and publishes only the final draft', async () => {
    vi.useFakeTimers()
    try {
      const harness = createHarness(vi.fn(), 0, 200)
      harness.apis.createMultiRenameSession.mockResolvedValue(snapshot())
      harness.apis.updateMultiRenamePreview.mockResolvedValue(
        snapshot({ revision: 2, preview: preview('final-a.txt') }),
      )
      await harness.controller.initialize('multi-rename-1', {
        entries: [entry('/work/a.txt')],
      })

      const first = harness.controller.updateOptions('multi-rename-1', {
        nameMask: 'first-[N]',
      })
      const second = harness.controller.updateOptions('multi-rename-1', {
        nameMask: 'final-[N]',
      })

      expect(harness.window()?.options.nameMask).toBe('final-[N]')
      expect(harness.window()?.previewPending).toBe(true)
      expect(harness.apis.updateMultiRenamePreview).not.toHaveBeenCalled()
      await vi.advanceTimersByTimeAsync(199)
      expect(harness.apis.updateMultiRenamePreview).not.toHaveBeenCalled()
      await vi.advanceTimersByTimeAsync(1)
      await Promise.all([first, second])

      expect(harness.apis.updateMultiRenamePreview).toHaveBeenCalledTimes(1)
      expect(harness.apis.updateMultiRenamePreview).toHaveBeenCalledWith(
        expect.objectContaining({
          options: expect.objectContaining({ nameMask: 'final-[N]' }),
        }),
      )
      expect(harness.window()?.previewPending).toBe(false)
    } finally {
      vi.useRealTimers()
    }
  })

  it('cancels a scheduled preview when its independent window closes', async () => {
    vi.useFakeTimers()
    try {
      const harness = createHarness(vi.fn(), 0, 200)
      harness.apis.createMultiRenameSession.mockResolvedValue(snapshot())
      await harness.controller.initialize('multi-rename-1', {
        entries: [entry('/work/a.txt')],
      })
      const update = harness.controller.updateOptions('multi-rename-1', {
        nameMask: 'later-[N]',
      })
      expect(harness.controller.closeWindow('multi-rename-1')).toBe(true)
      await update
      await vi.advanceTimersByTimeAsync(200)
      expect(harness.apis.updateMultiRenamePreview).not.toHaveBeenCalled()
      expect(harness.window('multi-rename-1')).toBeUndefined()
    } finally {
      vi.useRealTimers()
    }
  })

  it('transitions accepted apply to nonmodal running and adopts completion', async () => {
    const completed = vi.fn()
    const harness = createHarness(completed)
    harness.apis.createMultiRenameSession.mockResolvedValue(snapshot())
    harness.apis.startMultiRenameOperation.mockResolvedValue(
      snapshot({ status: 'running' }),
    )
    harness.apis.getMultiRenameSnapshot.mockResolvedValue(
      snapshot({ status: 'completed' }),
    )
    harness.apis.getMultiRenameSnapshot
      .mockResolvedValueOnce(snapshot({ status: 'running' }))
      .mockResolvedValueOnce(snapshot({ status: 'completed' }))
    await harness.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })

    await harness.controller.apply('multi-rename-1')
    expect(harness.window()).toEqual(
      expect.objectContaining({
        phase: 'applying',
        strictFocus: false,
        minimizable: true,
      }),
    )
    await vi.waitFor(() => {
      expect(harness.window()?.phase).toBe('completed')
      expect(harness.window()?.snapshot?.status).toBe('completed')
    })
    expect(completed).toHaveBeenCalledWith(
      expect.objectContaining({ id: 'multi-rename-1' }),
    )
  })

  it('retains preview rows while adopting row-free running progress', async () => {
    const harness = createHarness()
    const pending = deferred<MultiRenameSnapshot>()
    harness.apis.createMultiRenameSession.mockResolvedValue(snapshot())
    harness.apis.startMultiRenameOperation.mockResolvedValue(
      snapshot({ status: 'running' }),
    )
    harness.apis.getMultiRenameSnapshot
      .mockResolvedValueOnce(
        snapshot({
          status: 'running',
          preview: { ...preview(), rows: [] },
          processedCount: 1,
        }),
      )
      .mockReturnValueOnce(pending.promise)
    await harness.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })

    await harness.controller.apply('multi-rename-1')
    await vi.waitFor(() =>
      expect(harness.window()?.snapshot?.processedCount).toBe(1),
    )

    expect(harness.window()?.snapshot?.preview.rows).toHaveLength(1)
    expect(harness.window()?.snapshot?.preview.rows[0]?.oldPath).toBe(
      '/work/a.txt',
    )
    harness.controller.closeWindow('multi-rename-1')
    pending.resolve(snapshot({ status: 'canceled' }))
  })

  it('coalesces re-entrant Apply while the backend start is pending', async () => {
    const harness = createHarness()
    const started = deferred<MultiRenameSnapshot>()
    harness.apis.createMultiRenameSession.mockResolvedValue(snapshot())
    harness.apis.startMultiRenameOperation.mockReturnValue(started.promise)
    await harness.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })

    const first = harness.controller.apply('multi-rename-1')
    const second = harness.controller.apply('multi-rename-1')
    expect(harness.apis.startMultiRenameOperation).toHaveBeenCalledTimes(1)
    started.resolve(snapshot({ status: 'completed' }))
    await Promise.all([first, second])
    expect(harness.window()?.phase).toBe('completed')
    expect(harness.onStarted).toHaveBeenCalledTimes(1)
  })

  it('releases a frozen selection when closed during preference loading', async () => {
    const harness = createHarness()
    const loaded = deferred<MultiRenamePreferencesResult>()
    harness.apis.loadMultiRenamePreferences.mockReturnValue(loaded.promise)
    const initialized = harness.controller.initialize('multi-rename-1', {
      selectionRef: {
        id: 'frozen-1',
        sessionId: 'virtual-1',
        generation: 'generation-1',
        selectionVersion: 2,
        orderVersion: 4,
        sort: { column: 'name', direction: 'asc' },
      },
    })
    expect(harness.controller.closeWindow('multi-rename-1')).toBe(true)
    loaded.resolve(preferences(renameOptions))
    await initialized
    expect(harness.apis.releaseOperationSelection).toHaveBeenCalledWith(
      'frozen-1',
    )
    expect(harness.apis.createMultiRenameSession).not.toHaveBeenCalled()
  })

  it('closes a session returned after its window disappeared', async () => {
    const harness = createHarness()
    const created = deferred<MultiRenameSnapshot>()
    harness.apis.createMultiRenameSession.mockReturnValue(created.promise)
    const initialized = harness.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })
    await vi.waitFor(() =>
      expect(harness.apis.createMultiRenameSession).toHaveBeenCalled(),
    )
    expect(harness.controller.closeWindow('multi-rename-1')).toBe(true)
    created.resolve(snapshot())
    await initialized
    expect(harness.apis.closeMultiRenameSession).toHaveBeenCalledWith(
      'multi-rename-1',
    )
  })

  it('surfaces rejected session creation and thrown initialization errors', async () => {
    const rejected = createHarness()
    rejected.apis.createMultiRenameSession.mockResolvedValue(
      snapshot({ status: 'failed', error: 'selection went stale' }),
    )
    await rejected.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })
    expect(rejected.window()).toMatchObject({
      phase: 'failed',
      error: 'selection went stale',
    })

    const failed = createHarness()
    failed.apis.createMultiRenameSession.mockRejectedValue(
      new Error('backend unavailable'),
    )
    await failed.controller.initialize('multi-rename-1', {
      selectionRef: selectionReference(),
    })
    expect(failed.apis.releaseOperationSelection).toHaveBeenCalledWith(
      'frozen-1',
    )
    expect(failed.window()).toMatchObject({
      phase: 'failed',
      error: 'backend unavailable',
    })
  })

  it('recomputes exclusions, deeply merges options, and reports preference errors', async () => {
    const harness = createHarness()
    harness.apis.createMultiRenameSession.mockResolvedValue(snapshot())
    harness.apis.updateMultiRenamePreview.mockResolvedValue(snapshot())
    harness.apis.saveMultiRenamePreferences.mockResolvedValue({
      ...preferences(renameOptions),
      error: 'preferences are read only',
    })
    await harness.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })

    await harness.controller.updateOptions('multi-rename-1', {
      replacement: { ...renameOptions.replacement, enabled: true, find: 'a' },
      counter: { ...renameOptions.counter, padding: 3 },
    })
    expect(harness.window()?.options).toMatchObject({
      replacement: { enabled: true, find: 'a' },
      counter: { padding: 3 },
    })
    await harness.controller.toggleIncluded(
      'multi-rename-1',
      '/work/a.txt',
      false,
    )
    expect(harness.window()?.excludedPaths).toEqual(['/work/a.txt'])
    await harness.controller.toggleIncluded(
      'multi-rename-1',
      '/work/a.txt',
      true,
    )
    expect(harness.window()?.excludedPaths).toEqual([])
    expect(harness.reportError).toHaveBeenCalledWith(
      'preferences are read only',
    )
  })

  it('keeps the latest draft and surfaces preview failures', async () => {
    const harness = createHarness()
    harness.apis.createMultiRenameSession.mockResolvedValue(snapshot())
    harness.apis.updateMultiRenamePreview.mockRejectedValue('preview offline')
    await harness.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })
    await harness.controller.updateOptions('multi-rename-1', {
      nameMask: 'new-[N]',
    })
    expect(harness.window()).toMatchObject({
      previewPending: false,
      error: 'preview offline',
      options: { nameMask: 'new-[N]' },
      snapshot: { preview: { canApply: false } },
    })
    await harness.controller.apply('multi-rename-1')
    expect(harness.apis.startMultiRenameOperation).not.toHaveBeenCalled()
  })

  it('adopts a terminal apply directly and handles rejected or thrown starts', async () => {
    const completed = vi.fn()
    const direct = createHarness(completed)
    direct.apis.createMultiRenameSession.mockResolvedValue(snapshot())
    direct.apis.startMultiRenameOperation.mockResolvedValue(
      snapshot({ status: 'completed' }),
    )
    await direct.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })
    await direct.controller.apply('multi-rename-1')
    expect(direct.window()).toMatchObject({
      phase: 'completed',
      mutationPending: false,
      strictFocus: false,
    })
    expect(direct.onStarted).toHaveBeenCalledWith(
      expect.objectContaining({ id: 'multi-rename-1' }),
    )
    expect(completed).toHaveBeenCalledWith(
      expect.objectContaining({ id: 'multi-rename-1' }),
    )

    const rejected = createHarness()
    rejected.apis.createMultiRenameSession.mockResolvedValue(snapshot())
    rejected.apis.startMultiRenameOperation.mockResolvedValue(
      snapshot({ status: 'failed', error: 'revision changed' }),
    )
    await rejected.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })
    await rejected.controller.apply('multi-rename-1')
    expect(rejected.window()).toMatchObject({
      phase: 'setup',
      mutationPending: false,
      error: 'revision changed',
    })

    const thrown = createHarness()
    thrown.apis.createMultiRenameSession.mockResolvedValue(snapshot())
    thrown.apis.startMultiRenameOperation.mockRejectedValue('start offline')
    await thrown.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })
    await thrown.controller.apply('multi-rename-1')
    expect(thrown.window()).toMatchObject({
      phase: 'setup',
      mutationPending: false,
      error: 'start offline',
    })
  })

  it('adopts failed polling and polling transport errors', async () => {
    const failed = createHarness()
    failed.apis.createMultiRenameSession.mockResolvedValue(snapshot())
    failed.apis.startMultiRenameOperation.mockResolvedValue(
      snapshot({ status: 'running' }),
    )
    failed.apis.getMultiRenameSnapshot.mockResolvedValue(
      snapshot({ status: 'canceled', message: 'Canceled by user.' }),
    )
    await failed.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })
    await failed.controller.apply('multi-rename-1')
    await vi.waitFor(() =>
      expect(failed.window()).toMatchObject({
        phase: 'failed',
        error: 'Canceled by user.',
      }),
    )

    const offline = createHarness()
    offline.apis.createMultiRenameSession.mockResolvedValue(snapshot())
    offline.apis.startMultiRenameOperation.mockResolvedValue(
      snapshot({ status: 'running' }),
    )
    offline.apis.getMultiRenameSnapshot.mockRejectedValue(
      new Error('poll offline'),
    )
    await offline.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })
    await offline.controller.apply('multi-rename-1')
    await vi.waitFor(() =>
      expect(offline.window()).toMatchObject({
        phase: 'failed',
        error: 'poll offline',
      }),
    )
  })

  it('saves, selects, and deletes normalized presets', async () => {
    const harness = createHarness()
    harness.apis.loadMultiRenamePreferences.mockResolvedValue({
      preferences: {
        presets: [{ id: 'p1', name: 'Parent', options: renameOptions }],
        lastUsed: renameOptions,
        selectedPresetId: 'p1',
      },
    })
    harness.apis.createMultiRenameSession.mockResolvedValue(snapshot())
    harness.apis.updateMultiRenamePreview.mockResolvedValue(snapshot())
    await harness.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })

    await harness.controller.selectPreset('multi-rename-1', 'p1')
    expect(harness.apis.updateMultiRenamePreview).toHaveBeenCalled()
    await harness.controller.selectPreset('multi-rename-1', 'missing')
    await harness.controller.savePreset('multi-rename-1', '  My preset  ')
    expect(harness.apis.saveMultiRenamePreferences).toHaveBeenCalledWith(
      expect.objectContaining({
        presets: expect.arrayContaining([
          expect.objectContaining({ name: 'My preset' }),
        ]),
      }),
    )
    const savedPresetId = harness.window()?.selectedPresetId
    await harness.controller.updateOptions('multi-rename-1', {
      nameMask: 'edited-[N]',
    })
    expect(harness.window()).toMatchObject({
      selectedPresetId: savedPresetId,
      presetDirty: true,
    })
    await harness.controller.updatePreset('multi-rename-1', 'Renamed preset')
    expect(harness.window()?.presets).toEqual(
      expect.arrayContaining([
        expect.objectContaining({
          name: 'Renamed preset',
          options: expect.objectContaining({ nameMask: 'edited-[N]' }),
        }),
      ]),
    )
    expect(harness.window()?.presetDirty).toBe(false)
    const saveCount = harness.apis.saveMultiRenamePreferences.mock.calls.length
    await harness.controller.savePreset('multi-rename-1', '   ')
    expect(harness.apis.saveMultiRenamePreferences).toHaveBeenCalledTimes(
      saveCount,
    )
    await harness.controller.deletePreset('multi-rename-1', 'p1')
    expect(harness.window()?.presets).toEqual([
      expect.objectContaining({ name: 'Renamed preset' }),
    ])
  })

  it('cancels a running operation on close and treats missing windows as no-ops', async () => {
    const harness = createHarness()
    const polling = deferred<MultiRenameSnapshot>()
    harness.apis.createMultiRenameSession.mockResolvedValue(snapshot())
    harness.apis.startMultiRenameOperation.mockResolvedValue(
      snapshot({ status: 'running' }),
    )
    harness.apis.getMultiRenameSnapshot.mockReturnValue(polling.promise)
    await harness.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })
    await harness.controller.apply('multi-rename-1')
    expect(harness.controller.closeWindow('multi-rename-1')).toBe(true)
    expect(harness.apis.cancelMultiRenameOperation).toHaveBeenCalledWith(
      'multi-rename-1',
    )
    expect(harness.apis.closeMultiRenameSession).toHaveBeenCalledWith(
      'multi-rename-1',
    )
    expect(harness.controller.closeWindow('missing')).toBe(false)
    await harness.controller.updateOptions('missing', { nameMask: 'ignored' })
    await harness.controller.toggleIncluded('missing', '/missing', false)
    await harness.controller.apply('missing')
    await harness.controller.savePreset('missing', 'ignored')
    await harness.controller.updatePreset('missing', 'ignored')
    await harness.controller.selectPreset('missing', 'ignored')
    await harness.controller.deletePreset('missing', 'ignored')

    const unopened = createHarness()
    expect(unopened.controller.closeWindow('multi-rename-1')).toBe(true)
    expect(unopened.apis.closeMultiRenameSession).not.toHaveBeenCalled()
  })

  it('reports a failed session close after the window is gone', async () => {
    const harness = createHarness()
    harness.apis.createMultiRenameSession.mockResolvedValue(snapshot())
    harness.apis.closeMultiRenameSession.mockRejectedValue(
      new Error('close offline'),
    )
    await harness.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })
    expect(harness.controller.closeWindow('multi-rename-1')).toBe(true)
    await vi.waitFor(() =>
      expect(harness.reportError).toHaveBeenCalledWith('close offline'),
    )
  })

  it('normalizes missing preference fields and uses readable error fallbacks', async () => {
    const defaults = createHarness(vi.fn(), null)
    defaults.apis.loadMultiRenamePreferences.mockResolvedValue({
      preferences: {
        presets: undefined,
        lastUsed: undefined,
        selectedPresetId: undefined,
      },
      error: undefined,
    } as unknown as MultiRenamePreferencesResult)
    defaults.apis.createMultiRenameSession.mockResolvedValue(snapshot())
    await defaults.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })
    expect(defaults.window()).toMatchObject({
      presets: [],
      selectedPresetId: '',
      error: '',
    })
    defaults.apis.saveMultiRenamePreferences.mockImplementationOnce(
      async (value) =>
        ({
          preferences: { ...value, selectedPresetId: undefined },
        }) as unknown as MultiRenamePreferencesResult,
    )
    await defaults.controller.savePreset('multi-rename-1', 'Normalized')
    expect(defaults.window()?.selectedPresetId).toBe('')

    const messageOnly = createHarness()
    messageOnly.apis.createMultiRenameSession.mockResolvedValue(
      snapshot({ status: 'failed', error: '', message: 'Selection expired.' }),
    )
    await messageOnly.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })
    expect(messageOnly.window()?.error).toBe('Selection expired.')

    const generic = createHarness()
    generic.apis.createMultiRenameSession.mockResolvedValue(
      snapshot({ status: 'failed', error: '', message: '' }),
    )
    await generic.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })
    expect(generic.window()?.error).toBe('Multi-rename failed')
  })

  it('handles non-error initialization failures and closed eager initialization', async () => {
    const failed = createHarness()
    failed.apis.loadMultiRenamePreferences.mockRejectedValue('load offline')
    await failed.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })
    expect(failed.window()?.error).toBe('load offline')

    const closed = createHarness()
    const loaded = deferred<MultiRenamePreferencesResult>()
    closed.apis.loadMultiRenamePreferences.mockReturnValue(loaded.promise)
    const initialized = closed.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })
    closed.controller.closeWindow('multi-rename-1')
    loaded.resolve(preferences(renameOptions))
    await initialized
    expect(closed.apis.releaseOperationSelection).not.toHaveBeenCalled()
  })

  it('uses default apply and poll failure messages', async () => {
    const apply = createHarness()
    apply.apis.createMultiRenameSession.mockResolvedValue(snapshot())
    apply.apis.startMultiRenameOperation.mockResolvedValue(
      snapshot({ status: 'failed', error: '', message: '' }),
    )
    await apply.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })
    await apply.controller.apply('multi-rename-1')
    expect(apply.window()?.error).toBe('Multi-rename failed')

    const poll = createHarness()
    poll.apis.createMultiRenameSession.mockResolvedValue(snapshot())
    poll.apis.startMultiRenameOperation.mockResolvedValue(
      snapshot({ status: 'running' }),
    )
    poll.apis.getMultiRenameSnapshot.mockResolvedValue(
      snapshot({ status: 'failed', error: '', message: '' }),
    )
    await poll.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })
    await poll.controller.apply('multi-rename-1')
    await vi.waitFor(() =>
      expect(poll.window()?.error).toBe('Multi-rename failed'),
    )
  })

  it('serializes preference writes and surfaces preset persistence failures', async () => {
    const harness = createHarness()
    harness.apis.loadMultiRenamePreferences.mockResolvedValue({
      preferences: {
        presets: [{ id: 'p1', name: 'Preset', options: renameOptions }],
        lastUsed: renameOptions,
        selectedPresetId: 'p1',
      },
    })
    harness.apis.createMultiRenameSession.mockResolvedValue(snapshot())
    await harness.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })

    harness.apis.saveMultiRenamePreferences.mockRejectedValueOnce(
      new Error('save failed'),
    )
    await harness.controller.savePreset('multi-rename-1', 'New')
    expect(harness.window()?.error).toBe('save failed')

    harness.apis.saveMultiRenamePreferences.mockRejectedValueOnce(
      'save failed again',
    )
    await harness.controller.savePreset('multi-rename-1', 'Another')
    expect(harness.window()?.error).toBe('save failed again')

    harness.apis.saveMultiRenamePreferences.mockRejectedValueOnce(
      'update failed',
    )
    await harness.controller.updatePreset('multi-rename-1', 'Renamed')
    expect(harness.window()?.error).toBe('update failed')

    harness.apis.saveMultiRenamePreferences.mockRejectedValueOnce(
      new Error('update failed again'),
    )
    await harness.controller.updatePreset('multi-rename-1', '')
    expect(harness.window()?.error).toBe('update failed again')

    harness.apis.saveMultiRenamePreferences.mockRejectedValueOnce(
      new Error('delete failed'),
    )
    await harness.controller.deletePreset('multi-rename-1', 'p1')
    expect(harness.window()?.error).toBe('delete failed')

    harness.apis.saveMultiRenamePreferences.mockRejectedValueOnce(
      'delete failed again',
    )
    await harness.controller.deletePreset('multi-rename-1', 'p1')
    expect(harness.window()?.error).toBe('delete failed again')

    harness.apis.updateMultiRenamePreview.mockResolvedValue(snapshot())
    harness.apis.saveMultiRenamePreferences.mockRejectedValueOnce(
      'last used failed',
    )
    await harness.controller.updateOptions('multi-rename-1', {
      nameMask: 'edited-[N]',
    })
    expect(harness.reportError).toHaveBeenCalledWith('last used failed')
    expect(harness.window()).toMatchObject({
      selectedPresetId: 'p1',
      presetDirty: true,
    })
  })

  it('merges queued writes through shared preferences across two windows', async () => {
    const harness = createHarness()
    harness.apis.createMultiRenameSession.mockResolvedValue(snapshot())
    harness.apis.updateMultiRenamePreview.mockResolvedValue(snapshot())
    await harness.controller.initialize('multi-rename-1', {
      entries: [entry('/work/a.txt')],
    })
    await harness.controller.initialize('multi-rename-other', {
      entries: [entry('/work/b.txt')],
    })

    const firstSave = deferred<MultiRenamePreferencesResult>()
    harness.apis.saveMultiRenamePreferences
      .mockImplementationOnce(() => firstSave.promise)
      .mockImplementation(async (value) => ({ preferences: value }))
    const save = harness.controller.savePreset('multi-rename-1', 'Shared')
    await vi.waitFor(() =>
      expect(harness.apis.saveMultiRenamePreferences).toHaveBeenCalledTimes(1),
    )
    const edit = harness.controller.updateOptions('multi-rename-other', {
      nameMask: 'other-[N]',
    })
    const firstRequest =
      harness.apis.saveMultiRenamePreferences.mock.calls[0][0]
    firstSave.resolve({ preferences: firstRequest })
    await Promise.all([save, edit])

    const lastRequest =
      harness.apis.saveMultiRenamePreferences.mock.calls.at(-1)?.[0]
    expect(lastRequest.presets).toEqual([
      expect.objectContaining({ name: 'Shared' }),
    ])
    expect(harness.window('multi-rename-other')?.presets).toEqual([
      expect.objectContaining({ name: 'Shared' }),
    ])
  })
})

function createHarness(
  onCompleted = vi.fn(),
  pollIntervalMs: number | null = 0,
  previewDebounceMs = 0,
) {
  let windows: AppWindowState[] = [
    createMultiRenameWindow('multi-rename-1', 'left', 0, 0, 1, {
      width: 1000,
      height: 700,
    }),
    createMultiRenameWindow('multi-rename-other', 'right', 1, 1, 2, {
      width: 1000,
      height: 700,
    }),
    createAuditLogWindow('audit-1', 3, { width: 1000, height: 700 }),
  ]
  const apis = {
    createMultiRenameSession: vi.fn(),
    updateMultiRenamePreview: vi.fn(),
    startMultiRenameOperation: vi.fn(),
    getMultiRenameSnapshot: vi.fn(),
    cancelMultiRenameOperation: vi.fn(),
    closeMultiRenameSession: vi.fn(),
    releaseOperationSelection: vi.fn(),
    loadMultiRenamePreferences: vi
      .fn()
      .mockResolvedValue(preferences(renameOptions)),
    saveMultiRenamePreferences: vi
      .fn()
      .mockImplementation(async (value) => ({ preferences: value })),
  }
  const reportError = vi.fn()
  const onStarted = vi.fn()
  const controller = createMultiRenameController({
    apis,
    windows: {
      getWindows: () => windows,
      setWindows: (next) => {
        windows = next
      },
    },
    onCompleted,
    onStarted,
    reportError,
    previewDebounceMs,
    ...(pollIntervalMs === null ? {} : { pollIntervalMs }),
  })
  return {
    apis,
    reportError,
    onStarted,
    controller,
    window: (id?: string) =>
      windows.find(
        (window): window is MultiRenameWindowState =>
          window.kind === 'multi-rename' && (!id || window.id === id),
      ),
  }
}

function selectionReference() {
  return {
    id: 'frozen-1',
    sessionId: 'virtual-1',
    generation: 'generation-1',
    selectionVersion: 2,
    orderVersion: 4,
    sort: { column: 'name', direction: 'asc' },
  } as const
}

function entry(path: string): FileEntry {
  return {
    name: path.split('/').at(-1) ?? '',
    extension: 'txt',
    iconKey: '',
    kind: 'regular',
    locationKind: 'filesystem',
    sizeBytes: 1,
    modifiedUnixMillis: 0,
    isDir: false,
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    path,
  }
}

function preview(newName = 'renamed-a.txt') {
  return {
    rows: [
      {
        index: 0,
        included: true,
        oldPath: '/work/a.txt',
        oldName: 'a.txt',
        newPath: `/work/${newName}`,
        newName,
        parentPath: '/work',
        isDir: false,
        status: 'ready',
      },
    ],
    includedCount: 1,
    changedCount: 1,
    unchangedCount: 0,
    errorCount: 0,
    canApply: true,
  }
}

function snapshot(
  overrides: Partial<MultiRenameSnapshot> = {},
): MultiRenameSnapshot {
  return {
    sessionId: 'multi-rename-1',
    operationId: 'multi-rename-1',
    revision: 1,
    status: 'setup',
    preview: preview(),
    processedCount: 0,
    omittedIssues: 0,
    canceled: false,
    issues: [],
    ...overrides,
  }
}

function preferences(
  lastUsed: MultiRenameOptions,
): MultiRenamePreferencesResult {
  return {
    preferences: { presets: [], lastUsed, selectedPresetId: '' },
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((accept) => {
    resolve = accept
  })
  return { promise, resolve }
}
