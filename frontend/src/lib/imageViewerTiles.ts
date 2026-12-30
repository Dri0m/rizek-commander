export function createImageTileLoader<T>(options: {
  load: (url: string, signal: AbortSignal) => Promise<T>
  has: (url: string) => boolean
  publish: (url: string, value: T) => void
  release: (value: T) => void
  fail: (url: string, error: unknown) => void
  concurrency?: number
}) {
  let wanted = new Set<string>()
  let queue: string[] = []
  let disposed = false
  const active = new Map<string, AbortController>()
  const failed = new Set<string>()
  const limit = Math.max(1, options.concurrency ?? 4)

  function pump(): void {
    while (!disposed && active.size < limit && queue.length) {
      const url = queue.shift()!
      if (
        !wanted.has(url) ||
        active.has(url) ||
        options.has(url) ||
        failed.has(url)
      )
        continue
      const abort = new AbortController()
      active.set(url, abort)
      void options
        .load(url, abort.signal)
        .then((value) => {
          if (disposed || abort.signal.aborted || !wanted.has(url))
            options.release(value)
          else options.publish(url, value)
        })
        .catch((error) => {
          if (!disposed && !abort.signal.aborted && wanted.has(url)) {
            failed.add(url)
            options.fail(url, error)
          }
        })
        .finally(() => {
          active.delete(url)
          pump()
        })
    }
  }

  function request(urls: readonly string[]): void {
    if (disposed) return
    wanted = new Set(urls)
    queue = [...wanted]
    for (const [url, abort] of active) if (!wanted.has(url)) abort.abort()
    pump()
  }

  function dispose(): void {
    disposed = true
    wanted.clear()
    queue = []
    for (const abort of active.values()) abort.abort()
    failed.clear()
  }

  return { request, dispose }
}
