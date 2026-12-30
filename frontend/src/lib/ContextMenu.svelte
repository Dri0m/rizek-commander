<script module lang="ts">
  export type ContextMenuActionResult = boolean | void

  export type ContextMenuItem =
    | {
        kind: 'item'
        label: string
        secondaryLabel?: string
        ariaLabel?: string
        iconDataUrl?: string
        submenuClass?: string
        children?: ContextMenuItem[]
        action?: () => ContextMenuActionResult
        testId?: string
        tooltip?: string
      }
    | { kind: 'separator' }
</script>

<script lang="ts">
  import { onMount, tick } from 'svelte'
  import { planSubmenu } from './contextMenuGeometry'

  let {
    x,
    y,
    items,
    close,
    width,
  }: {
    x: number
    y: number
    items: ContextMenuItem[]
    close: () => void
    width?: number
  } = $props()

  let rootElement: HTMLDivElement | undefined = $state()
  let activePath = $state<number[]>([])
  let activeItemId = $state('')

  function itemTestId(label: string): string {
    return `context-menu-item-${label.toLowerCase().replace(/[^a-z0-9]+/g, '-')}`
  }

  function menuItemTestId(
    item: Extract<ContextMenuItem, { kind: 'item' }>,
  ): string {
    return item.testId ?? itemTestId(item.label)
  }

  function pathKey(path: number[]): string {
    return path.join('-')
  }

  function samePath(left: number[], right: number[]): boolean {
    return (
      left.length === right.length &&
      left.every((item, index) => item === right[index])
    )
  }

  function findItemPathById(
    nextItems: ContextMenuItem[],
    targetId: string,
  ): number[] | null {
    for (let itemIndex = 0; itemIndex < nextItems.length; itemIndex += 1) {
      const item = nextItems[itemIndex]
      if (item.kind !== 'item') continue
      if (menuItemTestId(item) === targetId) return [itemIndex]
      for (
        let childIndex = 0;
        childIndex < (item.children?.length ?? 0);
        childIndex += 1
      ) {
        const child = item.children?.[childIndex]
        if (child?.kind === 'item' && menuItemTestId(child) === targetId)
          return [itemIndex, childIndex]
      }
    }
    return null
  }

  function itemAtPath(path: number[]): ContextMenuItem | undefined {
    let currentItems = items
    let currentItem: ContextMenuItem | undefined

    for (const index of path) {
      currentItem = currentItems[index]
      if (!currentItem || currentItem.kind === 'separator') {
        return undefined
      }
      currentItems = currentItem.children ?? []
    }

    return currentItem
  }

  function itemsForPath(path: number[]): ContextMenuItem[] {
    if (path.length === 0) {
      return items
    }
    const parent = itemAtPath(path)
    return parent?.kind === 'item' ? (parent.children ?? []) : []
  }

  function siblingItems(path: number[]): ContextMenuItem[] {
    return itemsForPath(path.slice(0, -1))
  }

  function itemIndexes(nextItems: ContextMenuItem[]): number[] {
    return nextItems
      .map((item, index) => (item.kind === 'item' ? index : -1))
      .filter((index) => index >= 0)
  }

  function firstItemPath(basePath: number[]): number[] {
    const indexes = itemIndexes(itemsForPath(basePath))
    return indexes.length ? [...basePath, indexes[0]] : basePath
  }

  function lastItemPath(basePath: number[]): number[] {
    const indexes = itemIndexes(itemsForPath(basePath))
    return indexes.length
      ? [...basePath, indexes[indexes.length - 1]]
      : basePath
  }

  function focusPath(path: number[]): void {
    const requestedPath = [...path]
    activePath = requestedPath
    const item = itemAtPath(requestedPath)
    activeItemId = item?.kind === 'item' ? menuItemTestId(item) : ''
    void tick().then(() => {
      if (!samePath(activePath, requestedPath)) return
      const element = rootElement?.querySelector<HTMLButtonElement>(
        `[data-menu-path="${pathKey(requestedPath)}"]`,
      )
      element?.focus({ preventScroll: true })
      if (requestedPath.length > 1 && element) scrollMenuItemIntoView(element)
      if (requestedPath.length === 1) positionSubmenu(requestedPath[0])
    })
  }

  function scrollMenuItemIntoView(element: HTMLButtonElement): void {
    const menu = element.parentElement
    if (!menu) return
    const itemTop = element.offsetTop
    const itemBottom = itemTop + element.offsetHeight
    if (itemTop < menu.scrollTop) {
      menu.scrollTop = itemTop
    } else if (itemBottom > menu.scrollTop + menu.clientHeight) {
      menu.scrollTop = itemBottom - menu.clientHeight
    }
  }

  function activatePath(path: number[]): void {
    activePath = path
    const item = itemAtPath(path)
    activeItemId = item?.kind === 'item' ? menuItemTestId(item) : ''
  }

  function handleItemFocus(path: number[]): void {
    if (samePath(activePath, path)) return
    activatePath(path)
    if (path.length === 1) positionSubmenu(path[0])
  }

  function handleItemPointerMove(
    path: number[],
    element: HTMLButtonElement,
  ): void {
    if (samePath(activePath, path) && document.activeElement === element) return
    activatePath(path)
    element.focus({ preventScroll: true })
    if (path.length === 1) positionSubmenu(path[0])
  }

  function positionSubmenu(itemIndex: number): void {
    void tick().then(() => {
      const branch = rootElement?.querySelector<HTMLElement>(
        `[data-menu-branch="${itemIndex}"]`,
      )
      const submenu = rootElement?.querySelector<HTMLElement>(
        `[data-testid="context-submenu-${itemIndex}"]`,
      )
      if (!branch || !submenu) return
      const previousScrollTop = submenu.scrollTop
      submenu.style.left = ''
      submenu.style.top = ''
      submenu.style.maxHeight = ''
      const branchRect = branch.getBoundingClientRect()
      const submenuRect = submenu.getBoundingClientRect()
      const plan = planSubmenu(branchRect, submenuRect, {
        width: window.innerWidth,
        height: window.innerHeight,
      })
      submenu.style.maxHeight = `${plan.maxHeight}px`
      submenu.style.left = `${plan.left}px`
      submenu.style.top = `${plan.top}px`
      submenu.scrollTop = previousScrollTop
    })
  }

  function itemAriaLabel(
    item: Extract<ContextMenuItem, { kind: 'item' }>,
  ): string {
    return (
      item.ariaLabel ??
      [item.label, item.secondaryLabel].filter(Boolean).join(' ')
    )
  }

  function moveActive(delta: -1 | 1): void {
    const basePath = activePath.length ? activePath.slice(0, -1) : []
    const indexes = itemIndexes(
      activePath.length ? siblingItems(activePath) : items,
    )
    if (!indexes.length) {
      return
    }

    const currentIndex = activePath[activePath.length - 1]
    const currentPosition = indexes.indexOf(currentIndex)
    const nextPosition =
      currentPosition === -1
        ? delta > 0
          ? 0
          : indexes.length - 1
        : (currentPosition + delta + indexes.length) % indexes.length

    focusPath([...basePath, indexes[nextPosition]])
  }

  function focusSubmenu(): void {
    const item = itemAtPath(activePath)
    if (item?.kind !== 'item' || !item.children?.length) {
      return
    }
    focusPath(firstItemPath(activePath))
  }

  function focusParentMenu(): void {
    if (activePath.length <= 1) {
      return
    }
    focusPath(activePath.slice(0, -1))
  }

  function activateActiveItem(): void {
    const item = itemAtPath(activePath)
    if (item?.kind !== 'item') {
      return
    }
    if (item.children?.length) {
      focusSubmenu()
      return
    }
    activateItem(item)
  }

  function activateItem(
    item: Extract<ContextMenuItem, { kind: 'item' }>,
  ): void {
    const result = item.action?.()
    if (result !== false) {
      close()
    }
  }

  function focusFirstItem(): void {
    const basePath = activePath.length > 1 ? activePath.slice(0, -1) : []
    focusPath(firstItemPath(basePath))
  }

  function focusLastItem(): void {
    const basePath = activePath.length > 1 ? activePath.slice(0, -1) : []
    focusPath(lastItemPath(basePath))
  }

  function handleKeydown(event: KeyboardEvent): void {
    if (event.key === 'Tab') {
      close()
      return
    }

    if (
      ![
        'ArrowDown',
        'ArrowUp',
        'ArrowRight',
        'ArrowLeft',
        'Enter',
        ' ',
        'Escape',
        'Home',
        'End',
      ].includes(event.key)
    ) {
      return
    }

    event.preventDefault()
    event.stopPropagation()

    if (event.key === 'ArrowDown') {
      moveActive(1)
    } else if (event.key === 'ArrowUp') {
      moveActive(-1)
    } else if (event.key === 'ArrowRight') {
      focusSubmenu()
    } else if (event.key === 'ArrowLeft') {
      focusParentMenu()
    } else if (event.key === 'Enter' || event.key === ' ') {
      activateActiveItem()
    } else if (event.key === 'Escape') {
      close()
    } else if (event.key === 'Home') {
      focusFirstItem()
    } else if (event.key === 'End') {
      focusLastItem()
    }
  }

  function isActive(path: number[]): boolean {
    return samePath(activePath, path)
  }

  function isBranchActive(path: number[]): boolean {
    return (
      isActive(path) ||
      (activePath.length > path.length &&
        path.every((item, index) => item === activePath[index]))
    )
  }

  const menuStyle = $derived(
    `left: ${x}px; top: ${y}px;${width ? ` width: ${width}px;` : ''}`,
  )

  $effect(() => {
    const nextItems = items
    const currentId = activeItemId
    if (currentId) {
      const nextPath = findItemPathById(nextItems, currentId)
      if (nextPath && !samePath(nextPath, activePath)) {
        const restoreFocus =
          rootElement?.querySelector(`[data-testid="${currentId}"]`) ===
          document.activeElement
        activePath = nextPath
        if (restoreFocus) {
          void tick().then(() => {
            if (activeItemId !== currentId || !samePath(activePath, nextPath))
              return
            const element = rootElement?.querySelector<HTMLButtonElement>(
              `[data-testid="${currentId}"]`,
            )
            element?.focus({ preventScroll: true })
            if (element && nextPath.length > 1) scrollMenuItemIntoView(element)
          })
        }
      }
    }
    if (activePath.length > 0) positionSubmenu(activePath[0])
  })

  onMount(() => {
    rootElement?.focus({ preventScroll: true })
    focusFirstItem()
    const handleResize = () => {
      if (activePath.length > 0) positionSubmenu(activePath[0])
    }
    window.addEventListener('resize', handleResize)
    return () => window.removeEventListener('resize', handleResize)
  })
</script>

<div
  bind:this={rootElement}
  class="context-menu"
  data-testid="file-context-menu"
  role="menu"
  style={menuStyle}
  tabindex="-1"
  onkeydown={handleKeydown}
  onpointerdown={(event) => event.stopPropagation()}
  oncontextmenu={(event) => event.preventDefault()}
>
  {#each items as item, itemIndex}
    {#if item.kind === 'separator'}
      <div
        class="context-menu-separator"
        data-testid="context-menu-separator"
        role="separator"
      ></div>
    {:else if item.children?.length}
      <div
        class:active-context-menu-branch={isBranchActive([itemIndex])}
        class="context-menu-branch"
        data-menu-branch={itemIndex}
      >
        <button
          aria-expanded={isBranchActive([itemIndex])}
          aria-haspopup="menu"
          aria-label={itemAriaLabel(item)}
          class:active-context-menu-item={isActive([itemIndex])}
          class="context-menu-item context-menu-parent"
          data-menu-path={pathKey([itemIndex])}
          data-testid={menuItemTestId(item)}
          data-tooltip={item.tooltip}
          role="menuitem"
          tabindex="-1"
          type="button"
          onclick={(event) => event.preventDefault()}
          onfocus={() => handleItemFocus([itemIndex])}
          onpointermove={(event) =>
            handleItemPointerMove([itemIndex], event.currentTarget)}
        >
          {#if item.iconDataUrl}<img
              alt=""
              aria-hidden="true"
              class="context-menu-icon"
              src={item.iconDataUrl}
            />{/if}<span class="context-menu-label">{item.label}</span
          >{#if item.secondaryLabel}<span class="context-menu-secondary"
              >{item.secondaryLabel}</span
            >{/if}
          <span aria-hidden="true" class="context-menu-arrow">▶</span>
        </button>
        <div
          class:context-submenu-open-with={item.submenuClass ===
            'context-submenu-open-with'}
          class="context-submenu"
          data-testid={`context-submenu-${itemIndex}`}
          role="menu"
        >
          {#each item.children as child, childIndex (child.kind === 'item' ? menuItemTestId(child) : `separator-${childIndex}`)}
            {#if child.kind === 'separator'}
              <div class="context-menu-separator" role="separator"></div>
            {:else}
              <button
                class:active-context-menu-item={isActive([
                  itemIndex,
                  childIndex,
                ])}
                class="context-menu-item"
                aria-label={itemAriaLabel(child)}
                data-menu-path={pathKey([itemIndex, childIndex])}
                data-testid={menuItemTestId(child)}
                data-tooltip={child.tooltip}
                role="menuitem"
                tabindex="-1"
                type="button"
                onclick={() => activateItem(child)}
                onfocus={() => handleItemFocus([itemIndex, childIndex])}
                onpointermove={(event) =>
                  handleItemPointerMove(
                    [itemIndex, childIndex],
                    event.currentTarget,
                  )}
              >
                {#if child.iconDataUrl}<img
                    alt=""
                    aria-hidden="true"
                    class="context-menu-icon"
                    src={child.iconDataUrl}
                  />{/if}<span class="context-menu-label">{child.label}</span
                >{#if child.secondaryLabel}<span class="context-menu-secondary"
                    >{child.secondaryLabel}</span
                  >{/if}
              </button>
            {/if}
          {/each}
        </div>
      </div>
    {:else}
      <button
        class:active-context-menu-item={isActive([itemIndex])}
        class="context-menu-item"
        aria-label={itemAriaLabel(item)}
        data-menu-path={pathKey([itemIndex])}
        data-testid={menuItemTestId(item)}
        data-tooltip={item.tooltip}
        role="menuitem"
        tabindex="-1"
        type="button"
        onclick={() => activateItem(item)}
        onfocus={() => handleItemFocus([itemIndex])}
        onpointermove={(event) =>
          handleItemPointerMove([itemIndex], event.currentTarget)}
      >
        {#if item.iconDataUrl}<img
            alt=""
            aria-hidden="true"
            class="context-menu-icon"
            src={item.iconDataUrl}
          />{/if}<span class="context-menu-label">{item.label}</span
        >{#if item.secondaryLabel}<span class="context-menu-secondary"
            >{item.secondaryLabel}</span
          >{/if}
      </button>
    {/if}
  {/each}
</div>
