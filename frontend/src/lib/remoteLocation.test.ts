import { describe, expect, it } from 'vitest'
import {
  encodeRemotePath,
  joinRemotePath,
  parseRemotePath,
} from './remoteLocation'

describe('remote location paths', () => {
  it('round trips normalized UTF-8 server paths', () => {
    const encoded = encodeRemotePath('session-1', '/reports/žluťoučký file.txt')
    expect(parseRemotePath(encoded)).toEqual({
      sessionId: 'session-1',
      remotePath: '/reports/žluťoučký file.txt',
    })
    expect(
      joinRemotePath(encodeRemotePath('session-1', '/reports'), 'δelta.txt'),
    ).toBe(encodeRemotePath('session-1', '/reports/δelta.txt'))
  })

  it('returns null instead of throwing for malformed remote paths', () => {
    expect(parseRemotePath('rizek://remote/session-1/not-base64!')).toBeNull()
    expect(parseRemotePath('rizek://remote/session-1')).toBeNull()
    expect(
      parseRemotePath('rizek://remote/session-1/Lw?secret=true'),
    ).toBeNull()
    expect(parseRemotePath('rizek://remote/session-1/Lw==')).toBeNull()
    expect(parseRemotePath('rizek://remote/%2e/session-1/Lw')).toBeNull()
    expect(parseRemotePath('rizek://user@remote/session-1/Lw')).toBeNull()
    expect(parseRemotePath('rizek://remote/session-1/YWJj')).toBeNull()
    expect(
      parseRemotePath(encodeRawRemotePath('session-1', '/alpha/../beta')),
    ).toBeNull()
  })
})

function encodeRawRemotePath(sessionId: string, path: string): string {
  const bytes = new TextEncoder().encode(path)
  let binary = ''
  for (const byte of bytes) binary += String.fromCharCode(byte)
  return `rizek://remote/${sessionId}/${btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/g, '')}`
}
