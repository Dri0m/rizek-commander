import { mkdir, readdir, rm, writeFile } from 'node:fs/promises'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const defaultDistDir = resolve(
  dirname(fileURLToPath(import.meta.url)),
  '../dist',
)
const preservedEntries = new Set(['.gitkeep'])

export async function cleanDist(distDir = defaultDistDir) {
  await mkdir(distDir, { recursive: true })

  const entries = await readdir(distDir, { withFileTypes: true })
  await Promise.all(
    entries
      .filter((entry) => !preservedEntries.has(entry.name))
      .map((entry) =>
        rm(resolve(distDir, entry.name), { force: true, recursive: true }),
      ),
  )

  await writeFile(resolve(distDir, '.gitkeep'), '', { flag: 'a' })
}

if (
  process.argv[1] &&
  fileURLToPath(import.meta.url) === resolve(process.argv[1])
) {
  await cleanDist(process.argv[2] ? resolve(process.argv[2]) : defaultDistDir)
}
