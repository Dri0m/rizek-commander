<script lang="ts">
  import { tick } from 'svelte'

  interface OperationSelectorOption {
    value: string
    label: string
    disabled?: boolean
    testValue?: string
    tooltip?: string
  }

  let {
    value,
    options,
    disabled = false,
    ariaLabel,
    testId = `operation-selector-${ariaLabel.replace(/\s+/g, '-').toLowerCase()}`,
    optionTestIdPrefix = testId,
    optionTestIdSuffix = 'option',
    ariaDescribedby,
    tooltip,
    width = 64,
    menuWidth,
    menuZIndex = 90,
    select,
  }: {
    value: string
    options: OperationSelectorOption[]
    disabled?: boolean
    testId?: string
    optionTestIdPrefix?: string
    optionTestIdSuffix?: string
    ariaLabel: string
    ariaDescribedby?: string
    tooltip?: string
    width?: number | string
    menuWidth?: number
    menuZIndex?: number
    select: (value: string) => void
  } = $props()

  let open = $state(false)
  let activeIndex = $state(0)
  let trigger = $state<HTMLButtonElement>()
  let menu = $state<HTMLDivElement>()
  let menuStyle = $state('')
  const listboxId = $derived(`${testId}-listbox`)
  const helpId = $derived(`${testId}-help`)
  const describedBy = $derived(
    [ariaDescribedby, tooltip ? helpId : undefined].filter(Boolean).join(' ') ||
      undefined,
  )
  const selectedIndex = $derived(
    Math.max(
      0,
      options.findIndex((option) => option.value === value),
    ),
  )
  const selectedLabel = $derived(options[selectedIndex]?.label ?? '')

  $effect(() => {
    if (!open) {
      return
    }

    const onPointerDown = (event: PointerEvent) => {
      const target = event.target
      if (!(target instanceof Node)) {
        return
      }
      if (trigger?.contains(target) || menu?.contains(target)) {
        return
      }
      closeMenu(false)
    }
    const onReposition = () => updateMenuPosition()

    document.addEventListener('pointerdown', onPointerDown, true)
    window.addEventListener('resize', onReposition)
    window.addEventListener('scroll', onReposition, true)
    return () => {
      document.removeEventListener('pointerdown', onPointerDown, true)
      window.removeEventListener('resize', onReposition)
      window.removeEventListener('scroll', onReposition, true)
    }
  })

  $effect(() => {
    if (disabled && open) {
      closeMenu(false)
    }
  })

  function optionTestId(option: OperationSelectorOption): string {
    return `${optionTestIdPrefix}-${option.testValue ?? option.value}-${optionTestIdSuffix}`
  }

  function enabledIndex(startIndex: number, direction: 1 | -1): number {
    if (options.length === 0) {
      return 0
    }
    let index = startIndex
    for (let checked = 0; checked < options.length; checked += 1) {
      if (!options[index]?.disabled) {
        return index
      }
      index = (index + direction + options.length) % options.length
    }
    return startIndex
  }

  function firstEnabledIndex(): number {
    return enabledIndex(0, 1)
  }

  function lastEnabledIndex(): number {
    return enabledIndex(options.length - 1, -1)
  }

  function nextEnabledIndex(direction: 1 | -1): number {
    if (options.length === 0) {
      return activeIndex
    }
    return enabledIndex(
      (activeIndex + direction + options.length) % options.length,
      direction,
    )
  }

  function nextEnabledIndexFrom(index: number, direction: 1 | -1): number {
    if (options.length === 0) {
      return index
    }
    return enabledIndex(
      (index + direction + options.length) % options.length,
      direction,
    )
  }

  async function openMenu(nextIndex = selectedIndex): Promise<void> {
    if (disabled) {
      return
    }
    activeIndex = enabledIndex(nextIndex, 1)
    open = true
    await tick()
    updateMenuPosition()
    focusOption(activeIndex)
  }

  function closeMenu(restoreFocus = true): void {
    open = false
    if (restoreFocus) {
      trigger?.focus()
    }
  }

  function updateMenuPosition(): void {
    if (!trigger) {
      return
    }
    const rect = trigger.getBoundingClientRect()
    const maxHeight = 168
    const estimatedHeight = Math.min(maxHeight, options.length * 20 + 4)
    const below = window.innerHeight - rect.bottom
    const top =
      below < estimatedHeight && rect.top > below
        ? Math.max(0, rect.top - estimatedHeight - 1)
        : rect.bottom + 1
    const configuredWidth = typeof width === 'number' ? width : rect.width
    const widthValue = Math.max(menuWidth ?? configuredWidth, rect.width)
    menuStyle = `left: ${Math.round(rect.left)}px; top: ${Math.round(top)}px; width: ${Math.round(widthValue)}px; max-height: ${maxHeight}px; z-index: ${menuZIndex};`
  }

  async function focusOption(index: number): Promise<void> {
    await tick()
    if (!open || activeIndex !== index) {
      return
    }
    menu
      ?.querySelector<HTMLButtonElement>(`[data-option-index="${index}"]`)
      ?.focus()
  }

  function handleOptionFocus(
    index: number,
    option: OperationSelectorOption,
  ): void {
    if (option.disabled || activeIndex === index) {
      return
    }
    activeIndex = index
  }

  function handleOptionPointerMove(
    index: number,
    option: OperationSelectorOption,
    element: HTMLButtonElement,
  ): void {
    if (
      disabled ||
      option.disabled ||
      (activeIndex === index && document.activeElement === element)
    ) {
      return
    }
    activeIndex = index
    element.focus({ preventScroll: true })
  }

  function choose(option: OperationSelectorOption): void {
    if (disabled || option.disabled) {
      return
    }
    activeIndex = Math.max(
      0,
      options.findIndex((candidate) => candidate.value === option.value),
    )
    select(option.value)
    closeMenu()
  }

  function handleOptionClick(
    event: MouseEvent,
    option: OperationSelectorOption,
  ): void {
    event.preventDefault()
    event.stopPropagation()
    choose(option)
  }

  function handleTriggerKeydown(event: KeyboardEvent): void {
    if (disabled) {
      return
    }
    if (
      event.key === 'Enter' ||
      event.key === ' ' ||
      event.key === 'ArrowDown'
    ) {
      event.preventDefault()
      event.stopPropagation()
      void openMenu(
        event.key === 'ArrowDown'
          ? nextEnabledIndexFrom(selectedIndex, 1)
          : selectedIndex,
      )
      return
    }
    if (event.key === 'ArrowUp') {
      event.preventDefault()
      event.stopPropagation()
      void openMenu(nextEnabledIndexFrom(selectedIndex, -1))
    }
  }

  function handleOptionKeydown(event: KeyboardEvent): void {
    if (event.key === 'Alt') {
      return
    }
    if (event.key === 'Tab') {
      closeMenu(false)
      return
    }
    event.preventDefault()
    event.stopPropagation()
    if (event.key === 'Escape') {
      closeMenu()
      return
    }
    if (event.key === 'ArrowDown') {
      activeIndex = nextEnabledIndex(1)
      void focusOption(activeIndex)
      return
    }
    if (event.key === 'ArrowUp') {
      activeIndex = nextEnabledIndex(-1)
      void focusOption(activeIndex)
      return
    }
    if (event.key === 'Home') {
      activeIndex = firstEnabledIndex()
      void focusOption(activeIndex)
      return
    }
    if (event.key === 'End') {
      activeIndex = lastEnabledIndex()
      void focusOption(activeIndex)
      return
    }
    if (event.key === 'Enter' || event.key === ' ') {
      const option = options[activeIndex]
      if (option) {
        choose(option)
      }
    }
  }
</script>

<span
  class="operation-select-wrap"
  style={`width: ${typeof width === 'number' ? `${width}px` : width};`}
>
  <button
    bind:this={trigger}
    aria-controls={listboxId}
    aria-expanded={open}
    aria-haspopup="listbox"
    aria-label={`${ariaLabel}: ${selectedLabel}`}
    aria-describedby={describedBy}
    class="operation-select"
    data-tooltip={tooltip}
    data-testid={testId}
    {disabled}
    type="button"
    onclick={(event) => {
      event.stopPropagation()
      if (open) {
        closeMenu(false)
      } else {
        void openMenu()
      }
    }}
    onkeydown={handleTriggerKeydown}
  >
    <span class="operation-select-label">{selectedLabel}</span>
  </button>
  <span class="operation-select-arrow" aria-hidden="true">▾</span>
  {#if tooltip}<span id={helpId} class="visually-hidden">{tooltip}</span>{/if}
</span>

{#if open}
  <div
    bind:this={menu}
    id={listboxId}
    class="operation-select-menu"
    role="listbox"
    aria-label={ariaLabel}
    style={menuStyle}
    tabindex="-1"
  >
    {#each options as option, index (option.value)}
      <button
        aria-selected={option.value === value}
        aria-disabled={option.disabled ? 'true' : undefined}
        class:active-operation-option={index === activeIndex}
        class="operation-select-option"
        data-tooltip={option.tooltip}
        data-option-index={index}
        data-testid={optionTestId(option)}
        disabled={option.disabled}
        role="option"
        type="button"
        onclick={(event) => handleOptionClick(event, option)}
        onfocus={() => handleOptionFocus(index, option)}
        onkeydown={handleOptionKeydown}
        onpointermove={(event) =>
          handleOptionPointerMove(index, option, event.currentTarget)}
      >
        {option.label}
      </button>
    {/each}
  </div>
{/if}
