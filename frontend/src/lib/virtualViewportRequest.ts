import type { VirtualResultControllerState } from './virtualResultController'

export interface VirtualViewportRequest {
  epoch: number
  identity: string
}

export interface VirtualViewportRequestGuard {
  begin: (identity: string) => VirtualViewportRequest
  isCurrent: (request: VirtualViewportRequest, identity: string) => boolean
  invalidate: () => void
}

export function createVirtualViewportRequestGuard(): VirtualViewportRequestGuard {
  let epoch = 0
  return {
    begin(identity) {
      epoch += 1
      return { epoch, identity }
    },
    isCurrent(request, identity) {
      return request.epoch === epoch && request.identity === identity
    },
    invalidate() {
      epoch += 1
    },
  }
}

export function virtualViewportIdentity(
  state: VirtualResultControllerState | undefined,
  viewportVariant = '',
): string {
  if (!state) return JSON.stringify(['', viewportVariant])
  const { content } = state
  return JSON.stringify([
    content.surfaceId,
    content.descriptor.sessionId,
    content.descriptor.generation,
    content.descriptor.orderVersion,
    content.selection.token,
    content.selection.version,
    state.epoch,
    viewportVariant,
  ])
}
