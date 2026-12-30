<script lang="ts">
  import { tick } from 'svelte'
  import { formatVolumeSpace } from '../format'
  import {
    currentLocationLabel,
    diskInfoTestId,
    networkVolumeOptionTestId,
    volumeLabel,
    volumeNameTestId,
    volumeSelectorTestId,
  } from './panelView'
  import { builtinIconURL, volumeIconURL } from '../builtinIcons'
  import { panelsDisplayPreferences } from '../displayPreferences.svelte.js'
  import { isNetworkPath } from '../networkLocation'
  import {
    pathBelongsToSFTPSession,
    sftpSessionForPath,
    sftpSessionLabel,
    sftpSessionTooltip,
    sftpVolumeOptionTestId,
  } from '../sftpSessionDisk'
  import type { PanelID, SFTPSession, Volume } from '../types'

  interface Props {
    panelId: PanelID
    panelIndex: number
    volumes: Volume[]
    iconDataURLs?: ReadonlyMap<string, string>
    sftpSessions?: SFTPSession[]
    currentVolume: Volume | undefined
    currentPath: string
    panelLabel: string
    selectorOpen: boolean
    onRootDirectoryClick?: (
      panelIndex: number,
      mountPath: string,
      event: MouseEvent,
    ) => void
    onParentDirectoryClick?: (panelIndex: number, event: MouseEvent) => void
    onVolumeClick?: (
      panelIndex: number,
      mountPath: string,
      event: MouseEvent,
    ) => void
    onSFTPSessionClick?: (
      panelIndex: number,
      sessionId: string,
      event: MouseEvent,
    ) => void
    onSFTPSessionRootClick?: (
      panelIndex: number,
      sessionId: string,
      event: MouseEvent,
    ) => void
    onNetworkClick?: (panelIndex: number, event: MouseEvent) => void
    onVolumeSelectorToggle?: (
      panelId: PanelID,
      panelIndex: number,
      event: MouseEvent | KeyboardEvent,
    ) => void | Promise<void>
    onVolumeSelectorClose?: (panelId: PanelID) => void
  }

  let {
    panelId,
    panelIndex,
    volumes,
    iconDataURLs = new Map<string, string>(),
    sftpSessions = [],
    currentVolume,
    currentPath,
    panelLabel,
    selectorOpen,
    onRootDirectoryClick,
    onParentDirectoryClick,
    onVolumeClick,
    onSFTPSessionClick,
    onSFTPSessionRootClick,
    onNetworkClick,
    onVolumeSelectorToggle,
    onVolumeSelectorClose,
  }: Props = $props()

  let trigger = $state<HTMLButtonElement>()
  let menu = $state<HTMLDivElement>()
  let activeIndex = $state(0)
  let pendingFocusIndex = $state<number | null>(null)
  let previousSelectorOpen = $state(false)

  const networkLocation = $derived(isNetworkPath(currentPath))
  const currentSFTPSession = $derived(
    sftpSessionForPath(currentPath, sftpSessions),
  )
  const currentIconURL = $derived(
    currentSFTPSession
      ? builtinIconURL('sftp-server')
      : networkLocation
        ? builtinIconURL('network')
        : volumeIconURL(
            currentVolume,
            iconDataURLs,
            panelsDisplayPreferences.iconSet,
          ),
  )
  const locationLabel = $derived(
    currentSFTPSession
      ? sftpSessionLabel(currentSFTPSession)
      : currentLocationLabel({ path: currentPath }, currentVolume),
  )
  const optionCount = $derived(volumes.length + 1 + sftpSessions.length)
  const selectedIndex = $derived(currentSelectedIndex())
  const listboxId = $derived(`volume-selector-listbox-${panelId}`)
  const triggerLabel = $derived(
    `${panelLabel} volume selector: ${locationLabel}`,
  )

  $effect(() => {
    if (selectorOpen && !previousSelectorOpen) {
      const requestedFocusIndex = pendingFocusIndex
      const index = clampOptionIndex(requestedFocusIndex ?? selectedIndex)
      activeIndex = index
      pendingFocusIndex = null
      if (requestedFocusIndex !== null) {
        void focusOption(index)
      }
    } else if (!selectorOpen && previousSelectorOpen) {
      pendingFocusIndex = null
    }
    previousSelectorOpen = selectorOpen
  })

  $effect(() => {
    if (activeIndex >= optionCount) {
      activeIndex = Math.max(0, optionCount - 1)
    }
  })

  function currentSelectedIndex(): number {
    const volumeIndex = volumes.findIndex(
      (volume) => currentVolume?.mountPath === volume.mountPath,
    )
    if (volumeIndex >= 0) {
      return volumeIndex
    }
    if (networkLocation) {
      return volumes.length
    }
    if (currentSFTPSession) {
      const sessionIndex = sftpSessions.findIndex(
        (session) => session.sessionId === currentSFTPSession.sessionId,
      )
      if (sessionIndex >= 0) {
        return volumes.length + 1 + sessionIndex
      }
    }
    return 0
  }

  function clampOptionIndex(index: number): number {
    if (optionCount === 0) {
      return 0
    }
    return Math.min(Math.max(index, 0), optionCount - 1)
  }

  function nextOptionIndex(index: number, direction: 1 | -1): number {
    if (optionCount === 0) {
      return 0
    }
    return (index + direction + optionCount) % optionCount
  }

  function stopSelectorKey(event: KeyboardEvent): void {
    event.preventDefault()
    event.stopPropagation()
  }

  function optionElement(index: number): HTMLButtonElement | null {
    return (
      menu?.querySelector<HTMLButtonElement>(
        `[data-volume-option-index="${index}"]`,
      ) ?? null
    )
  }

  async function focusOption(index: number): Promise<void> {
    await tick()
    if (!selectorOpen || activeIndex !== index) {
      return
    }
    const option = optionElement(index)
    option?.focus({ preventScroll: true })
    option?.scrollIntoView({ block: 'nearest' })
  }

  function openSelector(
    event: MouseEvent | KeyboardEvent,
    focusIndex: number | null = null,
  ): void {
    pendingFocusIndex = focusIndex
    onVolumeSelectorToggle?.(panelId, panelIndex, event)
  }

  function closeSelector(restoreFocus: boolean): void {
    onVolumeSelectorClose?.(panelId)
    if (restoreFocus) {
      void tick().then(() => trigger?.focus({ preventScroll: true }))
    }
  }

  function handleTriggerKeydown(event: KeyboardEvent): void {
    if (event.key === 'Tab' && selectorOpen) {
      closeSelector(false)
      return
    }
    if (event.key === 'Escape' && selectorOpen) {
      stopSelectorKey(event)
      closeSelector(true)
      return
    }
    if (event.key === 'Enter' || event.key === ' ') {
      stopSelectorKey(event)
      if (selectorOpen) {
        void focusOption(activeIndex)
      } else {
        openSelector(event, selectedIndex)
      }
      return
    }
    if (event.key === 'ArrowDown') {
      stopSelectorKey(event)
      if (selectorOpen) {
        activeIndex = nextOptionIndex(activeIndex, 1)
        void focusOption(activeIndex)
      } else {
        openSelector(event, nextOptionIndex(selectedIndex, 1))
      }
      return
    }
    if (event.key === 'ArrowUp') {
      stopSelectorKey(event)
      if (selectorOpen) {
        activeIndex = nextOptionIndex(activeIndex, -1)
        void focusOption(activeIndex)
      } else {
        openSelector(event, nextOptionIndex(selectedIndex, -1))
      }
      return
    }
    if (selectorOpen) {
      event.stopPropagation()
    }
  }

  function handleOptionFocus(index: number): void {
    activeIndex = index
  }

  function handleOptionPointerMove(
    index: number,
    element: HTMLButtonElement,
  ): void {
    if (activeIndex === index && document.activeElement === element) {
      return
    }
    activeIndex = index
    element.focus({ preventScroll: true })
  }

  function handleOptionKeydown(event: KeyboardEvent): void {
    if (event.key === 'Tab') {
      event.stopPropagation()
      closeSelector(false)
      return
    }
    event.stopPropagation()
    if (
      !['ArrowDown', 'ArrowUp', 'Home', 'End', 'Enter', ' ', 'Escape'].includes(
        event.key,
      )
    ) {
      return
    }
    event.preventDefault()
    if (event.key === 'Escape') {
      closeSelector(true)
      return
    }
    if (event.key === 'ArrowDown') {
      activeIndex = nextOptionIndex(activeIndex, 1)
      void focusOption(activeIndex)
      return
    }
    if (event.key === 'ArrowUp') {
      activeIndex = nextOptionIndex(activeIndex, -1)
      void focusOption(activeIndex)
      return
    }
    if (event.key === 'Home') {
      activeIndex = 0
      void focusOption(activeIndex)
      return
    }
    if (event.key === 'End') {
      activeIndex = Math.max(0, optionCount - 1)
      void focusOption(activeIndex)
      return
    }
    optionElement(activeIndex)?.click()
  }
</script>

<div class="disk-info-row" data-testid={diskInfoTestId(panelId)}>
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div
    class="volume-selector"
    onpointerdown={(event) => event.stopPropagation()}
  >
    <button
      bind:this={trigger}
      aria-controls={listboxId}
      aria-expanded={selectorOpen}
      aria-haspopup="listbox"
      aria-label={triggerLabel}
      class="volume-selector-button"
      data-testid={volumeSelectorTestId(panelId)}
      type="button"
      onclick={(event) => {
        event.stopPropagation()
        openSelector(event)
      }}
      onkeydown={handleTriggerKeydown}
    >
      <span
        aria-hidden="true"
        class:network-icon={networkLocation}
        class:sftp-icon={Boolean(currentSFTPSession)}
        class="volume-icon"
      >
        <img src={currentIconURL} alt="" aria-hidden="true" draggable="false" />
      </span>
      <span class="volume-selector-label">{locationLabel}</span>
      <span class="volume-selector-arrow" aria-hidden="true">▾</span>
    </button>

    {#if selectorOpen}
      <div
        bind:this={menu}
        id={listboxId}
        class="volume-menu"
        role="listbox"
        aria-label="{panelLabel} volumes"
      >
        {#each volumes as volume, optionIndex (volume.id)}
          <button
            aria-selected={currentVolume?.mountPath === volume.mountPath}
            class:active-volume-option={activeIndex === optionIndex}
            class:selected-volume={currentVolume?.mountPath ===
              volume.mountPath}
            class="volume-option"
            role="option"
            data-volume-option-index={optionIndex}
            data-tooltip={volume.mountPath}
            type="button"
            onclick={(event) => {
              event.stopPropagation()
              onVolumeClick?.(panelIndex, volume.mountPath, event)
            }}
            onfocus={() => handleOptionFocus(optionIndex)}
            onkeydown={handleOptionKeydown}
            onpointermove={(event) =>
              handleOptionPointerMove(optionIndex, event.currentTarget)}
          >
            <span aria-hidden="true" class="volume-icon">
              <img
                src={volumeIconURL(
                  volume,
                  iconDataURLs,
                  panelsDisplayPreferences.iconSet,
                )}
                alt=""
                aria-hidden="true"
                draggable="false"
              />
            </span>
            <span class="volume-option-label">{volumeLabel(volume)}</span>
          </button>
        {/each}
        <button
          aria-selected={networkLocation}
          class:active-volume-option={activeIndex === volumes.length}
          class:selected-volume={networkLocation}
          class="volume-option"
          role="option"
          data-volume-option-index={volumes.length}
          data-testid={networkVolumeOptionTestId(panelId)}
          data-tooltip="Network"
          type="button"
          onclick={(event) => {
            event.stopPropagation()
            onNetworkClick?.(panelIndex, event)
          }}
          onfocus={() => handleOptionFocus(volumes.length)}
          onkeydown={handleOptionKeydown}
          onpointermove={(event) =>
            handleOptionPointerMove(volumes.length, event.currentTarget)}
        >
          <span aria-hidden="true" class="volume-icon network-icon">
            <img src={builtinIconURL('network')} alt="" draggable="false" />
          </span>
          <span class="volume-option-label">Network</span>
        </button>
        {#each sftpSessions as session, sessionIndex (session.sessionId)}
          {@const optionIndex = volumes.length + 1 + sessionIndex}
          <button
            aria-selected={pathBelongsToSFTPSession(
              currentPath,
              session.sessionId,
            )}
            class:active-volume-option={activeIndex === optionIndex}
            class:selected-volume={pathBelongsToSFTPSession(
              currentPath,
              session.sessionId,
            )}
            class="volume-option"
            role="option"
            data-volume-option-index={optionIndex}
            data-testid={sftpVolumeOptionTestId(panelId, session.sessionId)}
            data-tooltip={sftpSessionTooltip(session)}
            type="button"
            onclick={(event) => {
              event.stopPropagation()
              onSFTPSessionClick?.(panelIndex, session.sessionId, event)
            }}
            onfocus={() => handleOptionFocus(optionIndex)}
            onkeydown={handleOptionKeydown}
            onpointermove={(event) =>
              handleOptionPointerMove(optionIndex, event.currentTarget)}
          >
            <span aria-hidden="true" class="volume-icon sftp-icon">
              <img
                src={builtinIconURL('sftp-server')}
                alt=""
                draggable="false"
              />
            </span>
            <span class="volume-option-label">{sftpSessionLabel(session)}</span>
          </button>
        {/each}
      </div>
    {/if}
  </div>

  <span class="volume-name" data-testid={volumeNameTestId(panelId)}
    >[{locationLabel}]</span
  >
  <span class="volume-space"
    >{networkLocation || currentSFTPSession
      ? ''
      : formatVolumeSpace(currentVolume)}</span
  >
  <div
    class="panel-tool-buttons panel-tool-buttons-info"
    aria-label="{panelLabel} disk info tools"
  >
    <button
      aria-label="Root directory"
      class="command-button panel-tool-button"
      data-tooltip="Root directory"
      type="button"
      onclick={(event) => {
        event.stopPropagation()
        if (currentSFTPSession) {
          onSFTPSessionRootClick?.(
            panelIndex,
            currentSFTPSession.sessionId,
            event,
          )
        } else if (currentVolume?.mountPath) {
          onRootDirectoryClick?.(panelIndex, currentVolume.mountPath, event)
        }
      }}>\</button
    >
    <button
      aria-label="Parent directory"
      class="command-button panel-tool-button"
      data-tooltip="Parent directory"
      type="button"
      onclick={(event) => {
        event.stopPropagation()
        onParentDirectoryClick?.(panelIndex, event)
      }}>..</button
    >
  </div>
</div>
