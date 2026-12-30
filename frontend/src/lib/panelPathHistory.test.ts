import { describe, expect, it } from 'vitest'
import {
  createPanelPathHistories,
  mergeSessionPanelPathHistories,
  pathHistoryForPanel,
  persistablePanelPathHistories,
  pruneClosedSessionPanelPathHistories,
  recordPanelPathHistory,
} from './panelPathHistory'
import { encodeRemotePath } from './remoteLocation'

const sftpOneHome = encodeRemotePath('sftp-1', '/home')
const sftpTwoVar = encodeRemotePath('sftp-2', '/var')

describe('panel path history helpers', () => {
  it('creates empty per-panel histories', () => {
    const histories = createPanelPathHistories()

    expect(pathHistoryForPanel(histories, 'left')).toEqual([])
    expect(pathHistoryForPanel(histories, 'right')).toEqual([])
  })

  it('ignores blank paths', () => {
    const histories = createPanelPathHistories()
    const next = recordPanelPathHistory(histories, 'left', '   ')

    expect(next).toBe(histories)
    expect(pathHistoryForPanel(next, 'left')).toEqual([])
  })

  it('keeps names that differ only by trailing whitespace apart', () => {
    let histories = createPanelPathHistories()
    histories = recordPanelPathHistory(histories, 'left', '/a')
    histories = recordPanelPathHistory(histories, 'left', '/a ')

    expect(pathHistoryForPanel(histories, 'left')).toEqual(['/a ', '/a'])
  })

  it('deduplicates paths and moves revisits to the top', () => {
    let histories = createPanelPathHistories()

    histories = recordPanelPathHistory(histories, 'left', '/workspace')
    histories = recordPanelPathHistory(histories, 'left', '/workspace/docs')
    histories = recordPanelPathHistory(histories, 'left', '/workspace')

    expect(pathHistoryForPanel(histories, 'left')).toEqual([
      '/workspace',
      '/workspace/docs',
    ])
  })

  it('keeps panel histories isolated', () => {
    let histories = createPanelPathHistories()

    histories = recordPanelPathHistory(histories, 'left', '/left')
    histories = recordPanelPathHistory(histories, 'right', '/right')

    expect(pathHistoryForPanel(histories, 'left')).toEqual(['/left'])
    expect(pathHistoryForPanel(histories, 'right')).toEqual(['/right'])
  })

  it('caps history at the configured limit', () => {
    let histories = createPanelPathHistories()

    for (let index = 0; index < 25; index += 1) {
      histories = recordPanelPathHistory(histories, 'left', `/path-${index}`)
    }

    expect(pathHistoryForPanel(histories, 'left')).toHaveLength(20)
    expect(pathHistoryForPanel(histories, 'left')[0]).toBe('/path-24')
    expect(pathHistoryForPanel(histories, 'left')[19]).toBe('/path-5')
  })

  it('keeps SFTP entries out of persisted histories', () => {
    expect(
      persistablePanelPathHistories({
        left: [sftpOneHome, '/work', sftpTwoVar],
        right: ['/right'],
      }),
    ).toEqual({ left: ['/work'], right: ['/right'] })
  })

  it('merges persisted histories while keeping in-memory SFTP positions', () => {
    expect(
      mergeSessionPanelPathHistories(
        { left: ['/normalized-a', '/normalized-b', '/extra'], right: [] },
        { left: [sftpOneHome, '/a', sftpTwoVar, '/b'], right: [sftpTwoVar] },
      ),
    ).toEqual({
      left: [
        sftpOneHome,
        sftpTwoVar,
        '/normalized-a',
        '/normalized-b',
        '/extra',
      ],
      right: [sftpTwoVar],
    })
    expect(
      mergeSessionPanelPathHistories(
        { left: ['/b'], right: [] },
        { left: ['/a', sftpOneHome, '/b'], right: [] },
      ).left,
    ).toEqual([sftpOneHome, '/b'])
  })

  it('caps local and SFTP entries separately', () => {
    let histories = createPanelPathHistories()
    for (let index = 0; index < 5; index += 1) {
      histories = recordPanelPathHistory(histories, 'left', `/local-${index}`)
    }
    for (let index = 0; index < 25; index += 1) {
      histories = recordPanelPathHistory(
        histories,
        'left',
        encodeRemotePath('sftp-1', `/remote-${index}`),
      )
    }

    expect(persistablePanelPathHistories(histories).left).toEqual([
      '/local-4',
      '/local-3',
      '/local-2',
      '/local-1',
      '/local-0',
    ])
    expect(histories.left).toHaveLength(25)
    expect(histories.left[0]).toBe(encodeRemotePath('sftp-1', '/remote-24'))
  })

  it('prunes SFTP entries only for sessions that are no longer open', () => {
    const histories = {
      left: [sftpOneHome, '/work', sftpTwoVar],
      right: [sftpTwoVar, 'rizek://remote/sftp-2/not-base64!'],
    }

    expect(
      pruneClosedSessionPanelPathHistories(histories, new Set(['sftp-1'])),
    ).toEqual({ left: [sftpOneHome, '/work'], right: [] })

    const unchanged = { left: [sftpOneHome, '/work'], right: [] }
    expect(
      pruneClosedSessionPanelPathHistories(unchanged, new Set(['sftp-1'])),
    ).toBe(unchanged)
  })
})
