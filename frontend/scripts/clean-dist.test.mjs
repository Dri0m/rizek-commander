import { execFile } from 'node:child_process'
import {
  mkdtemp,
  mkdir,
  readdir,
  readFile,
  rm,
  stat,
  writeFile,
} from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { promisify } from 'node:util'
import { describe, expect, it } from 'vitest'

const execFileAsync = promisify(execFile)
const frontendRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')

describe('dist cleanup', () => {
  it('removes generated output while preserving the dist placeholder', async () => {
    const tempRoot = await mkdtemp(join(tmpdir(), 'rizek-clean-dist-'))
    const distDir = join(tempRoot, 'dist')
    await mkdir(join(distDir, 'assets'), { recursive: true })
    await writeFile(join(distDir, '.gitkeep'), '')
    await writeFile(join(distDir, 'stale.html'), 'stale')
    await writeFile(join(distDir, 'assets', 'stale.js'), 'stale')

    try {
      await execFileAsync(
        process.execPath,
        ['scripts/clean-dist.mjs', distDir],
        { cwd: frontendRoot },
      )

      await expect(stat(join(distDir, '.gitkeep'))).resolves.toBeTruthy()
      await expect(stat(join(distDir, 'stale.html'))).rejects.toMatchObject({
        code: 'ENOENT',
      })
      await expect(stat(join(distDir, 'assets'))).rejects.toMatchObject({
        code: 'ENOENT',
      })
      expect(await readdir(distDir)).toEqual(['.gitkeep'])
    } finally {
      await rm(tempRoot, { force: true, recursive: true })
    }
  })

  it('wires production builds through the dist cleaner before Vite', async () => {
    const packageJson = JSON.parse(
      await readFile(new URL('../package.json', import.meta.url), 'utf8'),
    )

    expect(packageJson.scripts.build).toBe(
      'node scripts/clean-dist.mjs && vite build',
    )
  })
})
