import {
  chmod,
  mkdir,
  mkdtemp,
  readFile,
  rm,
  stat,
  symlink,
  writeFile,
} from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { afterEach, describe, expect, it } from 'vitest'
import { normalizeGeneratedWhitespace } from './normalize-generated-whitespace.mjs'

const tempRoots = []

async function tempWailsRoot() {
  const root = await mkdtemp(join(tmpdir(), 'rizek-wailsjs-whitespace-'))
  tempRoots.push(root)
  await mkdir(join(root, 'go/main'), { recursive: true })
  await mkdir(join(root, 'runtime'), { recursive: true })
  return root
}

afterEach(async () => {
  await Promise.all(
    tempRoots
      .splice(0)
      .map((root) => rm(root, { force: true, recursive: true })),
  )
})

describe('generated Wails whitespace normalization', () => {
  it('reports clean files in check mode without writing', async () => {
    const root = await tempWailsRoot()
    const file = join(root, 'go/main/App.js')
    await writeFile(file, 'export function Clean() {}\n')

    const result = await normalizeGeneratedWhitespace({ root, check: true })

    expect(result.ok).toBe(true)
    expect(result.changed).toEqual([])
    expect(await readFile(file, 'utf8')).toBe('export function Clean() {}\n')
  })

  it('reports dirty files in check mode without writing', async () => {
    const root = await tempWailsRoot()
    const file = join(root, 'go/main/App.js')
    await writeFile(file, 'export function Dirty() {}  \n')

    const result = await normalizeGeneratedWhitespace({ root, check: true })

    expect(result.ok).toBe(false)
    expect(result.changed).toEqual([file])
    expect(await readFile(file, 'utf8')).toBe('export function Dirty() {}  \n')
  })

  it('strips trailing spaces and adds a final newline in fix mode', async () => {
    const root = await tempWailsRoot()
    const file = join(root, 'go/main/App.d.ts')
    await writeFile(file, 'export function Dirty(): Promise<void>; \t')

    const result = await normalizeGeneratedWhitespace({ root })

    expect(result.ok).toBe(false)
    expect(result.changed).toEqual([file])
    expect(await readFile(file, 'utf8')).toBe(
      'export function Dirty(): Promise<void>;\n',
    )
  })

  it('is idempotent after fixing generated files', async () => {
    const root = await tempWailsRoot()
    const file = join(root, 'go/models.ts')
    await writeFile(file, 'export namespace fsbrowser {  \n}\n')

    await normalizeGeneratedWhitespace({ root })
    const result = await normalizeGeneratedWhitespace({ root, check: true })

    expect(result.ok).toBe(true)
    expect(result.changed).toEqual([])
    expect(await readFile(file, 'utf8')).toBe(
      'export namespace fsbrowser {\n}\n',
    )
  })

  it('walks nested generated files and filters unsupported files', async () => {
    const root = await tempWailsRoot()
    const generated = join(root, 'runtime/runtime.js')
    const json = join(root, 'runtime/package.json')
    const unsupported = join(root, 'runtime/notes.txt')
    await writeFile(generated, 'export const runtime = true  \n')
    await writeFile(json, '{ "generated": true }  \n')
    await writeFile(unsupported, 'keep trailing whitespace  ')

    const result = await normalizeGeneratedWhitespace({ root })

    expect(result.changed).toEqual([json, generated])
    expect(await readFile(generated, 'utf8')).toBe(
      'export const runtime = true\n',
    )
    expect(await readFile(json, 'utf8')).toBe('{ "generated": true }\n')
    expect(await readFile(unsupported, 'utf8')).toBe(
      'keep trailing whitespace  ',
    )
  })

  it('skips symlinks', async () => {
    const root = await tempWailsRoot()
    const outsideRoot = await mkdtemp(join(tmpdir(), 'rizek-wailsjs-outside-'))
    tempRoots.push(outsideRoot)
    const target = join(outsideRoot, 'outside.js')
    const link = join(root, 'go/main/Linked.js')
    await writeFile(target, 'export const outside = true  ')
    await symlink(target, link)

    const result = await normalizeGeneratedWhitespace({ root })

    expect(result.ok).toBe(true)
    expect(await readFile(target, 'utf8')).toBe('export const outside = true  ')
  })

  it('preserves executable and non-executable modes', async () => {
    const root = await tempWailsRoot()
    const executable = join(root, 'go/main/App.js')
    const plain = join(root, 'runtime/runtime.d.ts')
    await writeFile(executable, 'export function App() {}  \n')
    await writeFile(plain, 'export declare function Runtime(): void  \n')
    await chmod(executable, 0o755)
    await chmod(plain, 0o644)

    await normalizeGeneratedWhitespace({ root })

    expect((await stat(executable)).mode & 0o777).toBe(0o755)
    expect((await stat(plain)).mode & 0o777).toBe(0o644)
  })

  it('preserves CRLF line endings when adding a final newline', async () => {
    const root = await tempWailsRoot()
    const file = join(root, 'runtime/runtime.js')
    await writeFile(file, 'export const one = 1  \r\nexport const two = 2')

    await normalizeGeneratedWhitespace({ root })

    expect(await readFile(file, 'utf8')).toBe(
      'export const one = 1\r\nexport const two = 2\r\n',
    )
  })
})
