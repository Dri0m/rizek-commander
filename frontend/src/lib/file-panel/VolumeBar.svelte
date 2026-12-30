<script lang="ts">
  import {
    diskBarTestId,
    networkDiskButtonTestId,
    volumeLabel,
  } from './panelView'
  import { builtinIconURL, volumeIconURL } from '../builtinIcons'
  import { panelsDisplayPreferences } from '../displayPreferences.svelte.js'
  import { isNetworkPath } from '../networkLocation'
  import type { DiskBarTarget } from '../diskContextMenu'
  import {
    pathBelongsToSFTPSession,
    sftpDiskButtonTestId,
    sftpSessionLabel,
    sftpSessionTooltip,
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
    onVolumeClick?: (
      panelIndex: number,
      mountPath: string,
      event: MouseEvent,
    ) => void
    onDiskContextMenu?: (
      panelIndex: number,
      target: DiskBarTarget,
      event: MouseEvent,
    ) => void
    onSFTPSessionClick?: (
      panelIndex: number,
      sessionId: string,
      event: MouseEvent,
    ) => void
    onNetworkClick?: (panelIndex: number, event: MouseEvent) => void
  }

  let {
    panelId,
    panelIndex,
    volumes,
    iconDataURLs = new Map<string, string>(),
    sftpSessions = [],
    currentVolume,
    currentPath,
    onVolumeClick,
    onDiskContextMenu,
    onSFTPSessionClick,
    onNetworkClick,
  }: Props = $props()
</script>

<div class="disk-bar" data-testid={diskBarTestId(panelId)}>
  {#each volumes as volume (volume.id)}
    <button
      class:mounted={currentVolume?.mountPath === volume.mountPath}
      class="disk-button"
      data-tooltip={volume.mountPath}
      type="button"
      onclick={(event) => {
        event.stopPropagation()
        onVolumeClick?.(panelIndex, volume.mountPath, event)
      }}
      oncontextmenu={(event) => {
        event.preventDefault()
        event.stopPropagation()
        onDiskContextMenu?.(
          panelIndex,
          { kind: 'volume', mountPath: volume.mountPath },
          event,
        )
      }}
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
      <span class="disk-label">{volumeLabel(volume)}</span>
    </button>
  {/each}
  <button
    class:mounted={isNetworkPath(currentPath)}
    class="disk-button network-disk-button"
    data-testid={networkDiskButtonTestId(panelId)}
    data-tooltip="Network"
    type="button"
    onclick={(event) => {
      event.stopPropagation()
      onNetworkClick?.(panelIndex, event)
    }}
    oncontextmenu={(event) => {
      event.preventDefault()
      event.stopPropagation()
      onDiskContextMenu?.(panelIndex, { kind: 'network' }, event)
    }}
  >
    <span aria-hidden="true" class="volume-icon network-icon">
      <img src={builtinIconURL('network')} alt="" draggable="false" />
    </span>
    <span class="disk-label">Network</span>
  </button>
  {#each sftpSessions as session (session.sessionId)}
    <button
      class:mounted={pathBelongsToSFTPSession(currentPath, session.sessionId)}
      class="disk-button sftp-disk-button"
      data-testid={sftpDiskButtonTestId(panelId, session.sessionId)}
      data-tooltip={sftpSessionTooltip(session)}
      type="button"
      onclick={(event) => {
        event.stopPropagation()
        onSFTPSessionClick?.(panelIndex, session.sessionId, event)
      }}
      oncontextmenu={(event) => {
        event.preventDefault()
        event.stopPropagation()
        onDiskContextMenu?.(
          panelIndex,
          { kind: 'sftp', sessionId: session.sessionId },
          event,
        )
      }}
    >
      <span aria-hidden="true" class="volume-icon sftp-icon">
        <img src={builtinIconURL('sftp-server')} alt="" draggable="false" />
      </span>
      <span class="disk-label">{sftpSessionLabel(session)}</span>
    </button>
  {/each}
</div>
