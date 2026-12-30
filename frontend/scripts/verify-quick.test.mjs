import { execFile } from 'node:child_process'
import {
  copyFile,
  mkdir,
  mkdtemp,
  readFile,
  rm,
  writeFile,
} from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { promisify } from 'node:util'
import { afterEach, expect, it } from 'vitest'

const execFileAsync = promisify(execFile)
const roots = []

afterEach(async () => {
  await Promise.all(
    roots.splice(0).map((root) => rm(root, { recursive: true, force: true })),
  )
})

it.each([
  {
    name: 'stops on package discovery failure',
    output: 'example/root',
    status: 7,
    expectedCode: 7,
  },
  {
    name: 'rejects an empty package list',
    output: '',
    status: 0,
    expectedCode: 1,
  },
  {
    name: 'passes all repository packages to tests and vet',
    output:
      'example/root\nexample/root/frontend/node_modules/ignored\nexample/root/internal',
    status: 0,
    expectedCode: 0,
  },
])('$name', async ({ output, status, expectedCode }) => {
  const root = await mkdtemp(join(tmpdir(), 'rizek-verify-quick-'))
  roots.push(root)
  const bin = join(root, 'bin')
  await mkdir(bin)
  await mkdir(join(root, 'scripts'))
  await mkdir(join(root, 'frontend'))
  await copyFile(
    new URL('../../scripts/verify-quick.sh', import.meta.url),
    join(root, 'scripts/verify-quick.sh'),
  )
  const log = join(root, 'calls')
  await writeFile(log, '')
  for (const command of ['git', 'gofmt', 'npm']) {
    await writeFile(
      join(bin, command),
      `#!/bin/sh\nprintf '%s\\n' '${command}' >> "$VERIFY_TEST_LOG"\n`,
      { mode: 0o755 },
    )
  }
  await writeFile(
    join(bin, 'go'),
    `#!/bin/sh
printf 'go %s\\n' "$*" >> "$VERIFY_TEST_LOG"
if [ "$1" = list ]; then
  printf '%s\\n' "$VERIFY_TEST_LIST"
  exit "$VERIFY_TEST_STATUS"
fi
`,
    { mode: 0o755 },
  )

  const run = execFileAsync('bash', [join(root, 'scripts/verify-quick.sh')], {
    env: {
      ...process.env,
      PATH: `${bin}:${process.env.PATH}`,
      VERIFY_TEST_LOG: log,
      VERIFY_TEST_LIST: output,
      VERIFY_TEST_STATUS: String(status),
    },
  })
  if (expectedCode) {
    await expect(run).rejects.toMatchObject({ code: expectedCode })
  } else {
    await run
  }
  const calls = (await readFile(log, 'utf8')).split('\n')
  expect(calls).toContain('go list ./...')
  if (expectedCode) {
    expect(calls.some((call) => /^go (test|vet)( |$)/.test(call))).toBe(false)
    expect(calls).not.toContain('npm')
  } else {
    expect(calls.filter((call) => /^go (test|vet)( |$)/.test(call))).toEqual([
      'go test example/root example/root/internal',
      'go vet example/root example/root/internal',
    ])
    expect(calls).toContain('npm')
  }
})
