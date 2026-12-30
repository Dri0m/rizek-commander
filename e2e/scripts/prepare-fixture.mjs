import {
  chmod,
  cp,
  mkdir,
  open,
  rm,
  symlink,
  utimes,
  writeFile,
} from 'node:fs/promises'
import { existsSync, readFileSync } from 'node:fs'
import { spawnSync } from 'node:child_process'
import { platform } from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const scriptDir = path.dirname(fileURLToPath(import.meta.url))
const repoRoot = path.resolve(scriptDir, '../..')
const sourceDir = path.join(repoRoot, 'e2e/fixtures/basic')
const workDir = path.join(repoRoot, '.e2e-work/basic')
const inaccessibleNetworkDir = path.join(
  workDir,
  'fake-network',
  'Public',
  'denied-folder',
)
const fixtureTime = new Date('2026-05-13T07:05:00.000Z')
const largeHexBuffer = Buffer.alloc(4_200_000)
for (let index = 0; index < largeHexBuffer.length; index += 1) {
  largeHexBuffer[index] = index % 256
}
const keyboardLines = Array.from(
  { length: 1400 },
  (_, index) =>
    `key-line-${String(index).padStart(4, '0')} ${'x'.repeat(54)}\n`,
).join('')
const wideLines = Array.from(
  { length: 20 },
  (_, index) =>
    `wide-line-${String(index).padStart(4, '0')} ${'w'.repeat(240)}\n`,
).join('')

await chmod(inaccessibleNetworkDir, 0o755).catch(() => {})
await rm(path.join(repoRoot, '.e2e-work'), { force: true, recursive: true })
await mkdir(path.dirname(workDir), { recursive: true })
await cp(sourceDir, workDir, { recursive: true })

await mkdir(path.join(workDir, 'empty-dir'), { recursive: true })
await mkdir(path.join(workDir, 'copy-target'), { recursive: true })
await mkdir(path.join(workDir, 'conflicts'), { recursive: true })
await mkdir(path.join(workDir, 'fake-network', 'Public'), { recursive: true })
await mkdir(path.join(workDir, 'fake-sftp'), { recursive: true })
await mkdir(inaccessibleNetworkDir, { recursive: true })
await mkdir(path.join(workDir, 'mac-clutter', '__MACOSX'), { recursive: true })

const deterministicFiles = new Map([
  ['.gitignore', 'ignored\n'],
  ['alpha.txt', 'alpha\n'],
  ['beta.md', 'beta markdown\n'],
  ['binary.bin', Buffer.from([0x00, 0x01, 0xb3, 0xc4, 0xdb, 0xff, 0x0a])],
  ['docs/deep/leaf/final.txt', 'deep leaf\n'],
  ['docs/note.txt', 'nested note\n'],
  ['fake-network/Public/remote-note.txt', 'remote note\n'],
  ['fake-sftp/remote-root.txt', 'sftp root\n'],
  ['fake-sftp/nested/remote-note.txt', 'sftp nested\n'],
  ['conflicts/alpha.txt', 'existing alpha\n'],
  ['keyboard-lines.txt', keyboardLines],
  ['large.txt', `${'large-line\n'.repeat(9000)}`],
  ['large-hex.bin', largeHexBuffer],
  ['multiline.txt', 'first line\nsecond line\nthird line\n'],
  ['wide-lines.txt', wideLines],
  ['mac-clutter/keep.txt', 'keep\n'],
  ['mac-clutter/.DS_Store', 'finder metadata\n'],
  ['mac-clutter/__MACOSX/keep.txt', 'archive metadata\n'],
  [
    'mac-clutter/._keep.txt',
    Buffer.from([0x00, 0x05, 0x16, 0x07, 0x00, 0x01, 0x00, 0x00, 0x61]),
  ],
])

for (const [relativePath, contents] of deterministicFiles) {
  const target = path.join(workDir, relativePath)
  await mkdir(path.dirname(target), { recursive: true })
  await writeFile(target, contents)
  await utimes(target, fixtureTime, fixtureTime)
}

const hugeCopyPath = path.join(workDir, 'huge-copy.bin')
const hugeCopyFile = await open(hugeCopyPath, 'w')
await hugeCopyFile.truncate(256 * 1024 * 1024)
await hugeCopyFile.close()
await utimes(hugeCopyPath, fixtureTime, fixtureTime)

if (platform() !== 'win32') {
  const pipePath = path.join(workDir, 'named-pipe')
  const result = spawnSync('mkfifo', [pipePath], { stdio: 'inherit' })
  if (result.status === 0) {
    await utimes(pipePath, fixtureTime, fixtureTime)
  }

  await symlink('alpha.txt', path.join(workDir, 'alpha-link.txt'))
  await symlink('docs', path.join(workDir, 'docs-link'))
  await symlink('missing.txt', path.join(workDir, 'broken-link.txt'))
  await symlink(
    'alpha.txt',
    path.join(
      workDir,
      'very-long-symlink-name-that-should-ellipsize-alpha-link.txt',
    ),
  )
}

for (const relativePath of [
  '.',
  'docs',
  'docs/deep',
  'docs/deep/leaf',
  'empty-dir',
]) {
  await utimes(path.join(workDir, relativePath), fixtureTime, fixtureTime)
}

await utimes(inaccessibleNetworkDir, fixtureTime, fixtureTime)

const localGoModCache = path.join(repoRoot, '.gomodcache')
const goModVersionMatch = readFileSync(
  path.join(repoRoot, 'go.mod'),
  'utf8',
).match(/^go\s+(\S+)/m)
const defaultGoToolchain = goModVersionMatch
  ? `go${goModVersionMatch[1]}`
  : undefined

const archiveResult = spawnSync(
  'go',
  ['run', './e2e/scripts/create_archives.go', workDir, 'root'],
  {
    cwd: repoRoot,
    env: {
      ...process.env,
      ...(process.env.GOTOOLCHAIN || !defaultGoToolchain
        ? {}
        : { GOTOOLCHAIN: defaultGoToolchain }),
      GOCACHE: process.env.GOCACHE || '/private/tmp/rizek-gocache',
      ...(!process.env.GOMODCACHE && existsSync(localGoModCache)
        ? { GOMODCACHE: localGoModCache }
        : {}),
    },
    stdio: 'inherit',
  },
)
if (archiveResult.status !== 0) {
  throw new Error('failed to create archive fixtures')
}

console.log(workDir)
