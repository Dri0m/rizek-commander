import type { HTMLInputAttributes } from 'svelte/elements'

type TextInputWritingAssistanceAttributes = Pick<
  HTMLInputAttributes,
  'autocomplete' | 'autocapitalize' | 'autocorrect' | 'spellcheck'
>

export const textInputWritingAssistanceOff: TextInputWritingAssistanceAttributes =
  {
    autocomplete: 'off',
    autocapitalize: 'off',
    autocorrect: 'off',
    spellcheck: 'false',
  }
