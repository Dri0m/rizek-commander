import { readdir, readFile, stat, writeFile } from 'node:fs/promises'
import { dirname, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const scriptDir = dirname(fileURLToPath(import.meta.url))
const defaultRoot = resolve(scriptDir, '../wailsjs')
const supportedExtensions = ['.d.ts', '.ts', '.js', '.json']

function supportsPath(path) {
  return supportedExtensions.some((extension) => path.endsWith(extension))
}

function normalizeText(text) {
  const newline = text.includes('\r\n') ? '\r\n' : '\n'
  let normalized = text.replace(/[ \t]+(?=\r?\n|$)/g, '')
  if (normalized.length > 0 && !normalized.endsWith('\n')) {
    normalized += newline
  }
  return normalized
}

async function generatedFiles(root) {
  const files = []

  async function visit(directory) {
    const entries = await readdir(directory, { withFileTypes: true })
    await Promise.all(
      entries.map(async (entry) => {
        const path = resolve(directory, entry.name)
        if (entry.isSymbolicLink()) return
        if (entry.isDirectory()) {
          await visit(path)
          return
        }
        if (entry.isFile() && supportsPath(path)) {
          files.push(path)
        }
      }),
    )
  }

  await visit(root)
  files.sort()
  return files
}

export async function normalizeGeneratedWhitespace(options = {}) {
  const root = resolve(options.root ?? defaultRoot)
  const check = options.check === true
  const changed = []

  for (const path of await generatedFiles(root)) {
    const beforeStat = await stat(path)
    const original = await readFile(path, 'utf8')
    const normalized = normalizeText(original)
    if (normalized === original) continue

    changed.push(path)
    if (!check) {
      await writeFile(path, normalized, { mode: beforeStat.mode })
    }
  }

  return {
    changed,
    ok: changed.length === 0,
    root,
  }
}

function usage() {
  return [
    'Usage: node scripts/normalize-generated-whitespace.mjs [--check] [root]',
    '',
    'Normalizes trailing whitespace and final newlines in generated Wails files.',
  ].join('\n')
}

if (
  process.argv[1] &&
  fileURLToPath(import.meta.url) === resolve(process.argv[1])
) {
  const args = process.argv.slice(2)
  const help = args.includes('-h') || args.includes('--help')
  if (help) {
    console.log(usage())
    process.exit(0)
  }

  const check = args.includes('--check')
  const positional = args.filter((arg) => arg !== '--check')
  if (positional.length > 1) {
    console.error(usage())
    process.exit(2)
  }

  const result = await normalizeGeneratedWhitespace({
    check,
    root: positional[0] ? resolve(positional[0]) : defaultRoot,
  })

  if (!result.ok) {
    const paths = result.changed.map((path) => relative(process.cwd(), path))
    if (check) {
      console.error('Generated Wails whitespace needs normalization:')
      for (const path of paths) {
        console.error(`  ${path}`)
      }
      process.exit(1)
    }
    for (const path of paths) {
      console.log(`normalized ${path}`)
    }
  }
}
