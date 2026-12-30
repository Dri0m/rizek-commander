import { describe, expect, it } from 'vitest'
import { pathSegments, pathSeparatorBeforeSegment } from './pathSegments'

describe('pathSegments', () => {
  it('returns only root for the filesystem root', () => {
    expect(pathSegments('/')).toEqual([{ label: '/', target: '/', root: true }])
  })

  it('maps path parts to cumulative targets', () => {
    expect(pathSegments('/foo/bar/baz/xyz/')).toEqual([
      { label: '/', target: '/', root: true },
      { label: 'foo', target: '/foo', root: false },
      { label: 'bar', target: '/foo/bar', root: false },
      { label: 'baz', target: '/foo/bar/baz', root: false },
      { label: 'xyz', target: '/foo/bar/baz/xyz', root: false },
    ])
  })

  it('normalizes repeated and trailing slashes', () => {
    expect(pathSegments('//foo///bar//')).toEqual([
      { label: '/', target: '/', root: true },
      { label: 'foo', target: '/foo', root: false },
      { label: 'bar', target: '/foo/bar', root: false },
    ])
  })

  it('keeps whitespace at the end of a folder name', () => {
    expect(pathSegments('/foo/bar ').at(-1)).toEqual({
      label: 'bar ',
      target: '/foo/bar ',
      root: false,
    })
  })

  it('returns no segments for blank paths', () => {
    expect(pathSegments('   ')).toEqual([])
  })

  it('renders the virtual network root as one breadcrumb', () => {
    expect(pathSegments('rizek://network')).toEqual([
      { label: 'Network', target: 'rizek://network', root: true },
    ])
  })
})

describe('pathSeparatorBeforeSegment', () => {
  it('does not duplicate the filesystem root slash', () => {
    const segments = pathSegments('/Users/tester')
    expect(pathSeparatorBeforeSegment(segments, 1)).toBe(false)
    expect(pathSeparatorBeforeSegment(segments, 2)).toBe(true)
  })

  it('separates an archive name from its first and later directories', () => {
    const segments = [
      {
        label: 'nested.tar.zst',
        target: 'rizek://archive/session',
        root: true,
      },
      {
        label: 'foofoo',
        target: 'rizek://archive/session/foofoo',
        root: false,
      },
      {
        label: 'icons',
        target: 'rizek://archive/session/foofoo/icons',
        root: false,
      },
    ]
    expect(pathSeparatorBeforeSegment(segments, 1)).toBe(true)
    expect(pathSeparatorBeforeSegment(segments, 2)).toBe(true)
  })

  it('does not duplicate a remote root trailing slash', () => {
    const segments = [
      {
        label: 'Fixture SFTP:/',
        target: 'rizek://remote/session/Lw',
        root: true,
      },
      {
        label: 'nested',
        target: 'rizek://remote/session/L25lc3RlZA',
        root: false,
      },
    ]
    expect(pathSeparatorBeforeSegment(segments, 1)).toBe(false)
  })
})
