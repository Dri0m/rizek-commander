import { describe, expect, it } from 'vitest'
import {
  createVirtualViewportRequestGuard,
  virtualViewportIdentity,
} from './virtualViewportRequest'
import type { VirtualResultControllerState } from './virtualResultController'

describe('virtual viewport request guard', () => {
  it.each([
    [
      'surface',
      (state) => {
        state.content.surfaceId = 'file-panel-right'
      },
    ],
    [
      'session',
      (state) => {
        state.content.descriptor.sessionId = 'flat-2'
      },
    ],
    [
      'generation',
      (state) => {
        state.content.descriptor.generation = 'generation-2'
      },
    ],
    [
      'order',
      (state) => {
        state.content.descriptor.orderVersion += 1
      },
    ],
    [
      'selection token',
      (state) => {
        state.content.selection.token = 'selection-2'
      },
    ],
    [
      'selection version',
      (state) => {
        state.content.selection.version += 1
      },
    ],
    [
      'epoch',
      (state) => {
        state.epoch += 1
      },
    ],
  ] satisfies [string, (state: VirtualResultControllerState) => void][])(
    'rejects a completion after only the %s changes',
    (_label, change) => {
      const guard = createVirtualViewportRequestGuard()
      const state = controllerState()
      const request = guard.begin(virtualViewportIdentity(state))
      expect(
        guard.isCurrent(
          request,
          virtualViewportIdentity(structuredClone(state)),
        ),
      ).toBe(true)
      change(state)
      expect(guard.isCurrent(request, virtualViewportIdentity(state))).toBe(
        false,
      )
    },
  )

  it('accepts only the latest request for the same complete identity', () => {
    const guard = createVirtualViewportRequestGuard()
    const state = controllerState()
    const first = guard.begin(virtualViewportIdentity(state))
    const second = guard.begin(virtualViewportIdentity(state))

    expect(guard.isCurrent(first, virtualViewportIdentity(state))).toBe(false)
    expect(guard.isCurrent(second, virtualViewportIdentity(state))).toBe(true)
    expect(
      guard.isCurrent(
        second,
        virtualViewportIdentity({ ...state, epoch: state.epoch + 1 }),
      ),
    ).toBe(false)
    guard.invalidate()
    expect(guard.isCurrent(second, virtualViewportIdentity(state))).toBe(false)
  })

  it('rejects a completion from a superseded viewport variant', () => {
    const guard = createVirtualViewportRequestGuard()
    const state = controllerState()
    const detailsRequest = guard.begin(
      virtualViewportIdentity(state, 'details'),
    )

    expect(
      guard.isCurrent(
        detailsRequest,
        virtualViewportIdentity(state, 'thumbnails'),
      ),
    ).toBe(false)
  })
})

function controllerState(): VirtualResultControllerState {
  return {
    content: {
      kind: 'virtual-result',
      source: 'flat-view',
      surfaceId: 'file-panel-left',
      descriptor: {
        sessionId: 'flat-1',
        generation: 'generation-1',
        path: '/work',
        displayPath: '/work',
        locationKind: 'filesystem',
        totalCount: 100,
        fileCount: 100,
        directoryCount: 0,
        knownFileBytes: 0,
        partial: false,
        truncated: false,
        orderVersion: 1,
        sort: { column: 'name', direction: 'asc' },
      },
      selection: {
        token: 'selection-1',
        generation: 'generation-1',
        version: 1,
        selectedCount: 0,
        selectedFileBytes: 0,
      },
    },
    loading: false,
    error: '',
    revision: 1,
    epoch: 1,
  }
}
