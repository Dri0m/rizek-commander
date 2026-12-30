import { createRequire } from 'node:module'

const require = createRequire(
  new URL('./frontend/package.json', import.meta.url),
)

const js = require('@eslint/js')
const prettier = require('eslint-config-prettier')
const playwright = require('eslint-plugin-playwright')
const svelteModule = require('eslint-plugin-svelte')
const globals = require('globals')
const tseslint = require('typescript-eslint')

const svelte = svelteModule.default ?? svelteModule

export default [
  {
    ignores: [
      '.bin/**',
      '.e2e-work/**',
      '.gomodcache/**',
      'build/**',
      'coverage/**',
      'frontend/coverage/**',
      'frontend/dist/**',
      'frontend/node_modules/**',
      'frontend/wailsjs/**',
      'playwright-report/**',
      'test-results/**',
    ],
  },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  ...svelte.configs['flat/recommended'],
  {
    files: [
      'frontend/src/**/*.{ts,svelte}',
      'frontend/scripts/**/*.mjs',
      'e2e/**/*.{js,mjs,ts}',
    ],
    languageOptions: {
      globals: {
        ...globals.browser,
        ...globals.node,
      },
    },
    rules: {
      '@typescript-eslint/no-explicit-any': 'off',
      '@typescript-eslint/no-unused-vars': [
        'error',
        { argsIgnorePattern: '^_', varsIgnorePattern: '^_' },
      ],
      '@typescript-eslint/no-require-imports': 'off',
      'no-undef': 'off',
      'prefer-const': 'off',
      'svelte/no-unused-svelte-ignore': 'off',
      'svelte/require-each-key': 'off',
      'no-restricted-syntax': [
        'error',
        {
          selector: 'TSAsExpression > TSNeverKeyword.typeAnnotation',
          message:
            'Avoid new `as never` casts around generated APIs; use typed facades or generated model aliases.',
        },
      ],
    },
  },
  {
    files: ['frontend/src/**/*.svelte'],
    languageOptions: {
      parserOptions: {
        parser: tseslint.parser,
      },
    },
  },
  {
    files: ['e2e/**/*.{js,mjs,ts}'],
    rules: {
      '@typescript-eslint/no-unused-vars': 'off',
    },
  },
  {
    files: ['e2e/tests/**/*.js'],
    ...playwright.configs['flat/recommended'],
    rules: {
      ...playwright.configs['flat/recommended'].rules,
      'playwright/no-conditional-expect': 'off',
      'playwright/no-conditional-in-test': 'off',
      'playwright/no-force-option': 'off',
      'playwright/no-unsafe-references': 'off',
      'playwright/no-useless-await': 'off',
      'playwright/no-wait-for-timeout': 'off',
      'playwright/prefer-web-first-assertions': 'off',
    },
  },
  {
    files: ['e2e/playwright.config.ts'],
    languageOptions: {
      globals: {
        ...globals.node,
        module: 'readonly',
        require: 'readonly',
        __dirname: 'readonly',
      },
    },
  },
  prettier,
]
