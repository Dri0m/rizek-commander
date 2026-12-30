import { fileURLToPath } from 'node:url'
import stylelint from 'stylelint'
import { expect, it } from 'vitest'

// package.json overrides the htmlparser2 that postcss-html asks for, and
// postcss-html relies on its internals. If they stop fitting together, styles
// in .svelte files could go unchecked without any error.
it.each([
  [
    'a style block',
    '<p>x</p>\n\n<style>\n  p {\n    color: #abc;\n  }\n</style>\n',
  ],
  ['a style attribute', '<p style="color: #abc">x</p>\n'],
  [
    'a style block after expressions',
    '<p title={a > b ? `<${c}>` : "</p>"} {...rest}>x</p>\n\n<style>\n  p {\n    color: #abc;\n  }\n</style>\n',
  ],
])('finds a hex color in %s', async (_name, code) => {
  const { results } = await stylelint.lint({
    code,
    codeFilename: fileURLToPath(
      new URL('../src/Planted.svelte', import.meta.url),
    ),
  })
  expect(results[0].warnings.map((warning) => warning.rule)).toContain(
    'color-no-hex',
  )
})
