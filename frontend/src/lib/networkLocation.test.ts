import { describe, expect, it, vi } from 'vitest'
import {
  NETWORK_ROOT_PATH,
  createNetworkLocationController,
  isFileOperationEntry,
  isNetworkEntry,
  isNetworkPath,
  panelIsNetworkLocation,
} from './networkLocation'
import type { FileEntry, NetworkOpenResult } from './types'

describe('network location helpers', () => {
  it('identifies virtual network paths and rows', () => {
    const networkEntry = entry(
      'NAS',
      'rizek://network/smb/abc',
      'network_location',
      true,
    )
    const fileEntry = entry('alpha.txt', '/tmp/alpha.txt', 'regular')

    expect(isNetworkPath(NETWORK_ROOT_PATH)).toBe(true)
    expect(isNetworkPath('RIZEK://NETWORK/smb/abc')).toBe(true)
    expect(isNetworkPath('rizek://networking')).toBe(false)
    expect(isNetworkPath('/Volumes/Public')).toBe(false)
    expect(isNetworkEntry(networkEntry)).toBe(true)
    expect(isNetworkEntry(fileEntry)).toBe(false)
    expect(isFileOperationEntry(networkEntry)).toBe(false)
    expect(isFileOperationEntry(fileEntry)).toBe(true)
    expect(panelIsNetworkLocation({ path: NETWORK_ROOT_PATH })).toBe(true)
  })

  it('opens a network location and navigates only after a mounted path returns', async () => {
    const navigatePanel = vi.fn()
    const refreshVolumes = vi.fn()
    const controller = createNetworkLocationController({
      apis: {
        openNetworkLocation: vi.fn(async () =>
          result({
            mountPath: '/Volumes/Public',
            mountPaths: ['/Volumes/Public'],
          }),
        ),
      },
      getPanelPath: () => NETWORK_ROOT_PATH,
      refreshVolumes,
      navigatePanel,
      setAppError: vi.fn(),
    })

    await controller.openLocation(
      'left',
      0,
      entry('Public', 'rizek://network/smb/abc', 'network_location', true),
    )

    expect(refreshVolumes).toHaveBeenCalledTimes(1)
    expect(navigatePanel).toHaveBeenCalledWith(0, '/Volumes/Public')
  })

  it('ignores stale network open results after panel path changes', async () => {
    let panelPath = NETWORK_ROOT_PATH
    let resolveOpen: (value: NetworkOpenResult) => void = () => {}
    const navigatePanel = vi.fn()
    const controller = createNetworkLocationController({
      apis: {
        openNetworkLocation: vi.fn(
          () =>
            new Promise<NetworkOpenResult>((resolve) => {
              resolveOpen = resolve
            }),
        ),
      },
      getPanelPath: () => panelPath,
      refreshVolumes: vi.fn(),
      navigatePanel,
      setAppError: vi.fn(),
    })

    const opened = controller.openLocation(
      'right',
      1,
      entry('Public', 'rizek://network/smb/abc', 'network_location', true),
    )
    panelPath = '/Users/tester'
    resolveOpen(
      result({ mountPath: '/Volumes/Public', mountPaths: ['/Volumes/Public'] }),
    )
    await opened

    expect(navigatePanel).not.toHaveBeenCalled()
  })

  it('ignores stale network open rejections after panel path changes', async () => {
    let panelPath = NETWORK_ROOT_PATH
    let rejectOpen: (error: Error) => void = () => {}
    const errors: string[] = []
    const controller = createNetworkLocationController({
      apis: {
        openNetworkLocation: vi.fn(
          () =>
            new Promise<NetworkOpenResult>((_, reject) => {
              rejectOpen = reject
            }),
        ),
      },
      getPanelPath: () => panelPath,
      refreshVolumes: vi.fn(),
      navigatePanel: vi.fn(),
      setAppError: (message) => errors.push(message),
    })

    const opened = controller.openLocation(
      'left',
      0,
      entry('Public', 'rizek://network/smb/abc', 'network_location', true),
    )
    panelPath = '/Users/tester'
    rejectOpen(new Error('auth failed'))
    await opened

    expect(errors).toEqual([])
  })

  it('reports network open errors and ignores canceled opens', async () => {
    const errors: string[] = []
    const makeController = (openResult: NetworkOpenResult) =>
      createNetworkLocationController({
        apis: { openNetworkLocation: vi.fn(async () => openResult) },
        getPanelPath: () => NETWORK_ROOT_PATH,
        refreshVolumes: vi.fn(),
        navigatePanel: vi.fn(),
        setAppError: (message) => errors.push(message),
      })

    await makeController(result({ error: 'auth failed' })).openLocation(
      'left',
      0,
      entry('Public', 'rizek://network/smb/abc', 'network_location', true),
    )
    await makeController(result({ canceled: true })).openLocation(
      'left',
      0,
      entry('Public', 'rizek://network/smb/abc', 'network_location', true),
    )

    expect(errors).toEqual(['auth failed'])
  })
})

function result(overrides: Partial<NetworkOpenResult>): NetworkOpenResult {
  return {
    path: 'rizek://network/smb/abc',
    mountPath: '',
    mountPaths: [],
    canceled: false,
    error: '',
    ...overrides,
  }
}

function entry(
  name: string,
  path: string,
  kind: FileEntry['kind'],
  isDir = false,
): FileEntry {
  return {
    name,
    extension: '',
    iconKey: kind,
    kind,
    sizeBytes: 0,
    modifiedUnixMillis: 0,
    isDir,
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    path,
  }
}
