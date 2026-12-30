import { parse } from 'svelte/compiler'
import { describe, expect, it } from 'vitest'
import { textInputWritingAssistanceOff } from './textInputAttributes'

const helperName = 'textInputWritingAssistanceOff'
const directWritingAssistanceAttributes = new Set([
  'autocomplete',
  'autocapitalize',
  'autocorrect',
  'spellcheck',
])

describe('text input attributes', () => {
  it('exports the shared writing assistance policy', () => {
    expect(textInputWritingAssistanceOff).toEqual({
      autocomplete: 'off',
      autocapitalize: 'off',
      autocorrect: 'off',
      spellcheck: 'false',
    })
  })

  it('uses the shared writing assistance policy on every non-checkbox input', async () => {
    const failures: string[] = []
    const sources = import.meta.glob('/src/**/*.svelte', {
      eager: true,
      import: 'default',
      query: '?raw',
    }) as Record<string, string>

    expect(Object.keys(sources).length).toBeGreaterThan(0)

    for (const [file, source] of Object.entries(sources)) {
      const ast = parse(source, { filename: file, modern: true })

      walkAst(ast.fragment, (node) => {
        if (!isInputElement(node) || isStaticCheckboxInput(node)) {
          return
        }

        const directAttributes = node.attributes
          .filter(isDirectWritingAssistanceAttribute)
          .map((attribute) => attribute.name)

        if (directAttributes.length > 0) {
          failures.push(
            `${file}: <input> repeats ${directAttributes.join(', ')} instead of using {...${helperName}}`,
          )
        }

        if (!hasTextInputWritingAssistanceSpread(node)) {
          failures.push(`${file}: <input> is missing {...${helperName}}`)
        }
      })
    }

    expect(failures).toEqual([])
  })
})

function walkAst(node: unknown, visitor: (node: SvelteNode) => void): void {
  if (!isObject(node)) {
    return
  }

  visitor(node)

  for (const value of Object.values(node)) {
    if (Array.isArray(value)) {
      value.forEach((child) => walkAst(child, visitor))
    } else {
      walkAst(value, visitor)
    }
  }
}

function isInputElement(node: SvelteNode): node is SvelteInputElement {
  return (
    node.type === 'RegularElement' &&
    node.name === 'input' &&
    Array.isArray(node.attributes)
  )
}

function isStaticCheckboxInput(node: SvelteInputElement): boolean {
  const typeAttribute = node.attributes.find(
    (attribute) => attribute.type === 'Attribute' && attribute.name === 'type',
  )
  return attributeText(typeAttribute) === 'checkbox'
}

function isDirectWritingAssistanceAttribute(
  attribute: SvelteAttribute,
): attribute is SvelteAttribute & { name: string } {
  return (
    attribute.type === 'Attribute' &&
    typeof attribute.name === 'string' &&
    directWritingAssistanceAttributes.has(attribute.name)
  )
}

function hasTextInputWritingAssistanceSpread(
  node: SvelteInputElement,
): boolean {
  return node.attributes.some(
    (attribute) =>
      attribute.type === 'SpreadAttribute' &&
      attribute.expression?.type === 'Identifier' &&
      attribute.expression.name === helperName,
  )
}

function attributeText(attribute: SvelteAttribute | undefined): string | null {
  if (
    !attribute ||
    attribute.value === true ||
    !Array.isArray(attribute.value)
  ) {
    return null
  }

  return attribute.value.length === 1 && attribute.value[0]?.type === 'Text'
    ? (attribute.value[0].data ?? null)
    : null
}

function isObject(value: unknown): value is SvelteNode {
  return typeof value === 'object' && value !== null
}

type SvelteNode = {
  type?: string
  name?: string
  attributes?: SvelteAttribute[]
  expression?: SvelteExpression
  value?: true | SvelteText[]
}

type SvelteInputElement = SvelteNode & {
  type: 'RegularElement'
  name: 'input'
  attributes: SvelteAttribute[]
}

type SvelteAttribute = {
  type: 'Attribute' | 'SpreadAttribute' | string
  name?: string
  expression?: SvelteExpression
  value?: true | SvelteText[]
}

type SvelteExpression = {
  type?: string
  name?: string
}

type SvelteText = {
  type?: string
  data?: string
}
