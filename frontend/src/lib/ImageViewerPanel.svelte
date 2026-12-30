<script module lang="ts">
  import { backendApi } from './backendApi'
  import { createImageViewerNativeInput } from './imageViewerNativeInput'
  const acquireNativeInput = createImageViewerNativeInput(
    backendApi.setImageViewerNativeInput,
  )
</script>

<script lang="ts">
  import { onMount, untrack } from 'svelte'
  import { textInputWritingAssistanceOff } from './textInputAttributes'
  import type { ImageViewerState } from './imageViewerController'
  import {
    clampImageTransform,
    fitImage,
    resizeImage,
    zoomImage,
    type ImageTransform,
  } from './imageViewerGeometry'
  import { createImageViewerRenderer } from './imageViewerRenderer'

  let {
    viewerState,
    onExit,
    textureCacheBytes = 128 * 1024 * 1024,
    onInteractionGuard = () => true,
  }: {
    viewerState: ImageViewerState
    onExit: () => void
    textureCacheBytes?: number
    onInteractionGuard?: () => boolean
  } = $props()
  let surface: HTMLDivElement
  let canvas: HTMLCanvasElement
  let viewport = $state({ width: 1, height: 1 })
  let transform = $state<ImageTransform>({ scale: 1, x: 0, y: 0 })
  let fit = $state(true)
  let drawn = $state(false)
  let error = $state('')
  let renderer = $state.raw<ReturnType<typeof createImageViewerRenderer>>()
  let pixelRatio = $state(1)
  let videoElement: HTMLVideoElement | undefined = $state.raw()
  let videoSize = $state({ width: 0, height: 0 })
  let rotation = $state(0)
  let paused = $state(true)
  let looping = $state(false)
  let duration = $state(0)
  let currentTime = $state(0)
  let volume = $state(1)
  let muted = $state(false)
  const videoURL = $derived(viewerState.image?.videoUrl)
  let nativeInput = false
  let drag: { id: number; x: number; y: number } | undefined
  let gestureScale = 1
  let sessionId = ''
  let failedFallbackURL = $state('')
  const fallback = $derived(
    viewerState.fallback?.url !== failedFallbackURL
      ? viewerState.fallback
      : undefined,
  )
  const image = $derived(
    viewerState.image?.width ? viewerState.image : undefined,
  )
  const media = $derived(
    videoURL && videoSize.width
      ? rotation % 180
        ? { width: videoSize.height, height: videoSize.width }
        : videoSize
      : image,
  )

  $effect(() => {
    const id =
      image?.sessionId ?? (videoURL ? viewerState.image?.sessionId : '') ?? ''
    if (id !== sessionId) {
      sessionId = id
      drawn = false
      error = ''
      fit = true
      videoSize = { width: 0, height: 0 }
      rotation = 0
      paused = true
      duration = 0
      currentTime = 0
      if (image)
        transform = fitImage(
          image,
          untrack(() => viewport),
        )
    }
  })
  $effect(() => {
    renderer?.update(image, viewport, transform, pixelRatio, textureCacheBytes)
  })

  $effect(() => {
    const video = videoElement
    return () => {
      if (video) {
        video.pause()
        video.removeAttribute('src')
        video.load()
      }
    }
  })
  $effect(() => {
    const bottom = videoURL ? 40 : 0
    if (surface) {
      const rect = surface.getBoundingClientRect()
      viewport = {
        width: Math.max(1, rect.width),
        height: Math.max(1, rect.height - bottom),
      }
    }
  })
  function loadedVideo(): void {
    if (!videoElement) return
    videoSize = {
      width: videoElement.videoWidth,
      height: videoElement.videoHeight,
    }
    duration = Number.isFinite(videoElement.duration)
      ? videoElement.duration
      : 0
    if (!videoSize.width || !videoSize.height) {
      error = 'This file has no supported video track.'
      return
    }
    drawn = true
    refit()
  }
  async function togglePlayback(): Promise<void> {
    const video = videoElement
    if (!video || !onInteractionGuard()) return
    if (!video.paused) video.pause()
    else {
      try {
        await video.play()
      } catch {
        if (video !== videoElement) return
        error =
          'Video could not be played. Its video or audio codec may be unsupported.'
      }
    }
  }
  function rotateVideo(delta: number): void {
    if (!onInteractionGuard()) return
    rotation = (rotation + delta + 360) % 360
    refit()
  }
  function timeLabel(seconds: number): string {
    const value = Math.max(0, Math.floor(seconds || 0))
    return `${Math.floor(value / 60)}:${String(value % 60).padStart(2, '0')}`
  }
  function refit(): void {
    if (!media || !onInteractionGuard()) return
    fit = true
    transform = fitImage(media, viewport)
  }
  function actualSize(): void {
    if (!media || !onInteractionGuard()) return
    fit = false
    transform = zoomImage(
      media,
      viewport,
      transform,
      1 / (pixelRatio * transform.scale),
      { x: viewport.width / 2, y: viewport.height / 2 },
    )
  }
  function zoom(factor: number, x: number, y: number): void {
    if (!media || !onInteractionGuard()) return
    const rect = surface.getBoundingClientRect()
    fit = false
    transform = zoomImage(media, viewport, transform, factor, {
      x: x - rect.left,
      y: y - rect.top,
    })
  }
  function pan(dx: number, dy: number): void {
    if (!media || !onInteractionGuard()) return
    fit = false
    transform = clampImageTransform(media, viewport, {
      ...transform,
      x: transform.x + dx,
      y: transform.y + dy,
    })
  }
  function wheel(event: WheelEvent): void {
    if ((event.target as Element).closest('.image-viewer-controls')) return
    event.preventDefault()
    if (nativeInput) return
    const units =
      event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? viewport.height : 1
    if (event.altKey || event.shiftKey)
      pan(-event.deltaX * units, -event.deltaY * units)
    else
      zoom(
        Math.exp(Math.max(-1, Math.min(1, -event.deltaY * units * 0.002))),
        event.clientX,
        event.clientY,
      )
  }
  function pointerDown(event: PointerEvent): void {
    if (
      (event.target as Element).closest('.image-viewer-controls') ||
      !onInteractionGuard()
    )
      return
    surface.focus({ preventScroll: true })
    if (event.button !== 1) return
    event.preventDefault()
    surface.setPointerCapture(event.pointerId)
    drag = { id: event.pointerId, x: event.clientX, y: event.clientY }
  }
  function pointerMove(event: PointerEvent): void {
    if (!drag || drag.id !== event.pointerId) return
    pan(event.clientX - drag.x, event.clientY - drag.y)
    drag = { ...drag, x: event.clientX, y: event.clientY }
  }
  function releaseDrag(): void {
    if (drag && surface.hasPointerCapture(drag.id))
      surface.releasePointerCapture(drag.id)
    drag = undefined
  }
  function initializeRenderer(): void {
    renderer?.dispose()
    try {
      renderer = createImageViewerRenderer(
        canvas,
        () => {
          drawn = true
        },
        (message) => {
          error = message
        },
      )
    } catch (cause) {
      error = cause instanceof Error ? cause.message : String(cause)
    }
  }
  onMount(() => {
    let releaseNativeInput: (() => void) | undefined
    let resolution: MediaQueryList
    const updatePixelRatio = () => {
      pixelRatio = window.devicePixelRatio || 1
      resolution?.removeEventListener('change', updatePixelRatio)
      resolution = window.matchMedia(`(resolution: ${pixelRatio}dppx)`)
      resolution.addEventListener('change', updatePixelRatio)
    }
    updatePixelRatio()
    window.addEventListener('resize', updatePixelRatio)
    initializeRenderer()
    const contextLost = (event: Event) => {
      event.preventDefault()
      renderer?.dispose()
      renderer = undefined
      error = 'Graphics context lost. Waiting for recovery…'
    }
    const contextRestored = () => {
      error = ''
      initializeRenderer()
    }
    canvas.addEventListener('webglcontextlost', contextLost)
    canvas.addEventListener('webglcontextrestored', contextRestored)
    const observer = new ResizeObserver(([entry]) => {
      const next = {
        width: Math.max(1, entry.contentRect.width),
        height: Math.max(1, entry.contentRect.height - (videoURL ? 40 : 0)),
      }
      if (media)
        transform = fit
          ? fitImage(media, next)
          : resizeImage(media, viewport, next, transform)
      viewport = next
    })
    observer.observe(surface)
    surface.addEventListener('wheel', wheel, { passive: false })
    const native = (event: Event) => {
      if (!nativeInput) return
      const value = (
        event as CustomEvent<{
          x: number
          y: number
          dx: number
          dy: number
          scale: number
          kind: string
        }>
      ).detail
      if (value.kind === 'pan') pan(value.dx, value.dy)
      else
        zoom(
          value.kind === 'zoom' ? value.scale : Math.exp(value.dy * 0.04),
          value.x,
          value.y,
        )
    }
    surface.addEventListener('rizek:image-input', native)
    const gesture = (event: Event) => {
      event.preventDefault()
      const value = event as Event & {
        scale: number
        clientX: number
        clientY: number
      }
      if (event.type === 'gesturestart') gestureScale = 1
      if (!nativeInput && event.type === 'gesturechange')
        zoom(value.scale / gestureScale, value.clientX, value.clientY)
      gestureScale = value.scale || 1
    }
    for (const type of ['gesturestart', 'gesturechange', 'gestureend'])
      surface.addEventListener(type, gesture, { passive: false })
    // Native NSEvent supplies precise scrolling, which DOM wheel events lack.
    // Browser-based development/tests use the explicit wheel/modifier fallback.
    if (
      /AppleWebKit/.test(navigator.userAgent) &&
      !/Chrome|Chromium|Edg/.test(navigator.userAgent)
    ) {
      releaseNativeInput = acquireNativeInput((enabled) => {
        nativeInput = enabled
      })
    }
    window.addEventListener('blur', releaseDrag)
    return () => {
      releaseDrag()
      observer.disconnect()
      resolution.removeEventListener('change', updatePixelRatio)
      window.removeEventListener('resize', updatePixelRatio)
      canvas.removeEventListener('webglcontextlost', contextLost)
      canvas.removeEventListener('webglcontextrestored', contextRestored)
      renderer?.dispose()
      surface.removeEventListener('wheel', wheel)
      surface.removeEventListener('rizek:image-input', native)
      for (const type of ['gesturestart', 'gesturechange', 'gestureend'])
        surface.removeEventListener(type, gesture)
      window.removeEventListener('blur', releaseDrag)
      releaseNativeInput?.()
    }
  })
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions (custom pan/zoom and playback surface participates in panel keyboard focus) -->
<div
  bind:this={surface}
  class="image-viewer-surface"
  data-image-viewer
  data-scale={transform.scale}
  data-x={transform.x}
  data-y={transform.y}
  data-rotation={rotation}
  data-testid="image-viewer"
  role="application"
  aria-label={videoURL ? 'Video viewer' : 'Image viewer'}
  tabindex="0"
  onkeydown={(event) => {
    if (
      !videoURL ||
      event.target !== surface ||
      event.altKey ||
      event.metaKey ||
      event.ctrlKey
    )
      return
    if (event.key === ' ') {
      event.preventDefault()
      event.stopPropagation()
      void togglePlayback()
    } else if (
      (event.key === 'ArrowLeft' || event.key === 'ArrowRight') &&
      videoElement &&
      onInteractionGuard()
    ) {
      event.preventDefault()
      event.stopPropagation()
      videoElement.currentTime = Math.max(
        0,
        Math.min(
          duration,
          videoElement.currentTime + (event.key === 'ArrowLeft' ? -5 : 5),
        ),
      )
    }
  }}
  onpointerdown={pointerDown}
  onpointermove={pointerMove}
  onpointerup={releaseDrag}
  onpointercancel={releaseDrag}
  onlostpointercapture={releaseDrag}
  oncontextmenu={(event) => event.preventDefault()}
>
  {#if fallback && !drawn && !videoURL}
    <img
      class="image-viewer-fallback"
      data-testid="image-viewer-fallback"
      data-quality={fallback.kind}
      src={fallback.url}
      alt={viewerState.name}
      draggable="false"
      onerror={(event) => {
        const url = event.currentTarget.getAttribute('src') ?? ''
        if (url === viewerState.fallback?.url) failedFallbackURL = url
      }}
    />
  {/if}
  <canvas bind:this={canvas} class="image-viewer-canvas" aria-hidden="true"
  ></canvas>
  {#if videoURL}
    {#key viewerState.image?.sessionId}
      <div
        class="video-viewer-frame"
        style:width="{media?.width ?? 0}px"
        style:height="{media?.height ?? 0}px"
        style:transform="translate({transform.x}px, {transform.y}px) scale({transform.scale})"
      >
        <!-- svelte-ignore a11y_media_has_caption (basic local playback does not provide subtitle tracks) -->
        <video
          bind:this={videoElement}
          src={videoURL}
          preload="metadata"
          playsinline
          loop={looping}
          bind:muted
          bind:volume
          data-testid="video-viewer-player"
          style:width="{videoSize.width}px"
          style:height="{videoSize.height}px"
          style:transform="translate(-50%, -50%) rotate({rotation}deg)"
          onloadedmetadata={loadedVideo}
          onplay={() => {
            paused = false
            error = ''
          }}
          onpause={() => {
            paused = true
          }}
          onended={() => {
            paused = true
          }}
          ontimeupdate={() => {
            currentTime = videoElement?.currentTime ?? 0
          }}
          onerror={() => {
            error =
              'Video could not be loaded. The file may be unavailable or its video/audio codec unsupported.'
          }}
        ></video>
      </div>
    {/key}
    <div
      class="image-viewer-controls video-viewer-controls"
      role="toolbar"
      aria-label="Video controls"
    >
      <button
        type="button"
        disabled={!drawn || !!error}
        onclick={togglePlayback}
        aria-label={paused ? 'Play' : 'Pause'}>{paused ? '▶' : 'Ⅱ'}</button
      >
      <span>{timeLabel(currentTime)}</span>
      <input
        {...textInputWritingAssistanceOff}
        class="video-timeline"
        type="range"
        min="0"
        max={duration || 0}
        step="0.01"
        value={currentTime}
        disabled={!duration}
        aria-label="Playback position"
        oninput={(event) => {
          if (videoElement && onInteractionGuard())
            videoElement.currentTime = Number(event.currentTarget.value)
        }}
      />
      <span>{timeLabel(duration)}</span>
      <button
        type="button"
        aria-label="Mute"
        aria-pressed={muted}
        onclick={() => {
          if (onInteractionGuard()) muted = !muted
        }}>{muted ? 'Unmute' : 'Mute'}</button
      >
      <input
        {...textInputWritingAssistanceOff}
        class="video-volume"
        type="range"
        min="0"
        max="1"
        step="0.05"
        value={volume}
        aria-label="Volume"
        oninput={(event) => {
          if (onInteractionGuard()) volume = Number(event.currentTarget.value)
        }}
      />
      <button
        type="button"
        aria-pressed={looping}
        onclick={() => {
          if (onInteractionGuard()) looping = !looping
        }}>Loop</button
      >
    </div>
  {/if}
  {#if image?.animationUrl}
    {#key image.sessionId}
      <img
        class="image-viewer-animation"
        src={image.animationUrl}
        data-session-id={image.sessionId}
        alt={viewerState.name}
        draggable="false"
        style:width="{image.width}px"
        style:height="{image.height}px"
        style:transform="translate({transform.x}px, {transform.y}px) scale({transform.scale})"
        onload={(event) => {
          if (
            event.currentTarget.getAttribute('data-session-id') ===
            image?.sessionId
          )
            drawn = true
        }}
        onerror={(event) => {
          if (
            event.currentTarget.getAttribute('data-session-id') ===
            image?.sessionId
          )
            error = 'Animated image could not be loaded.'
        }}
      />
    {/key}
  {/if}
  <div class="image-viewer-controls" role="toolbar" aria-label="Image controls">
    <span class="image-viewer-name" title={viewerState.name}
      >{viewerState.name || 'Image viewer'}</span
    >
    {#if media}<span data-testid="image-viewer-zoom"
        >{Math.round(transform.scale * pixelRatio * 100)}%</span
      >{/if}
    <button
      type="button"
      disabled={!media}
      onclick={refit}
      data-testid="image-viewer-fit">Fit</button
    >
    <button
      type="button"
      disabled={!media}
      onclick={actualSize}
      data-testid="image-viewer-actual">100%</button
    >
    {#if videoURL}
      <button
        type="button"
        disabled={!drawn}
        aria-label="Rotate left"
        onclick={() => rotateVideo(-90)}>↶</button
      >
      <button
        type="button"
        disabled={!drawn}
        aria-label="Rotate right"
        onclick={() => rotateVideo(90)}>↷</button
      >
    {/if}
    <button
      type="button"
      onclick={() => {
        if (onInteractionGuard()) onExit()
      }}
      data-testid="image-viewer-exit"
      aria-label="Close Image viewer">×</button
    >
  </div>
  {#if error || viewerState.phase === 'error' || viewerState.phase === 'empty' || (!drawn && !fallback)}
    <div
      class="image-viewer-message"
      role="status"
      aria-live="polite"
      data-testid="image-viewer-message"
    >
      {error ||
        viewerState.message ||
        (videoURL ? 'Loading video…' : 'Loading image…')}
    </div>
  {:else if viewerState.phase === 'preview' || (viewerState.phase === 'loading' && fallback)}
    <div class="image-viewer-refining" role="status">
      Preparing image detail…
    </div>
  {/if}
</div>

<style>
  .video-viewer-frame {
    position: absolute;
    top: 0;
    left: 0;
    transform-origin: 0 0;
    pointer-events: none;
  }

  .video-viewer-frame video {
    position: absolute;
    top: 50%;
    left: 50%;
    max-width: none;
  }

  .image-viewer-controls.video-viewer-controls {
    top: auto;
    bottom: 6px;
    height: 28px;
  }

  .video-timeline {
    flex: 1;
    min-width: 30px;
    width: 0;
  }

  .video-volume {
    width: 50px;
    min-width: 25px;
  }

  .image-viewer-surface {
    position: relative;
    width: 100%;
    height: 100%;
    overflow: hidden;
    outline: none;
    background: var(--rz-image-bg);
    color: var(--rz-image-text);
    touch-action: none;
    user-select: none;
  }

  .image-viewer-surface:focus-visible {
    outline: 1px solid var(--rz-image-focus-ring);
    outline-offset: -1px;
  }

  .image-viewer-canvas {
    display: block;
    width: 100%;
    height: 100%;
  }

  .image-viewer-fallback {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: contain;
    pointer-events: none;
  }

  .image-viewer-animation {
    position: absolute;
    top: 0;
    left: 0;
    max-width: none;
    transform-origin: 0 0;
    pointer-events: none;
  }

  .image-viewer-controls {
    position: absolute;
    top: 6px;
    right: 6px;
    left: 6px;
    display: flex;
    gap: 6px;
    align-items: center;
    padding: 3px 5px;
    background: var(--rz-surface-chrome);
    color: var(--rz-text-primary);
  }

  .image-viewer-controls button {
    min-width: 26px;
    height: 23px;
    padding: 0 5px;
  }

  .image-viewer-name {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .image-viewer-message {
    position: absolute;
    top: 50%;
    left: 50%;
    width: min(80%, 440px);
    padding: 12px;
    background: var(--rz-image-message-bg);
    text-align: center;
    overflow-wrap: anywhere;
    transform: translate(-50%, -50%);
    font-size: 13px;
  }

  .image-viewer-refining {
    position: absolute;
    right: 8px;
    bottom: 8px;
    padding: 3px 5px;
    background: var(--rz-image-refining-bg);
    font-size: var(--rz-font-size-caption);
  }
</style>
