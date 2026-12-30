// Left/right viewers can mount while the previous bridge call is in flight.
// Serialize ownership changes so an old component cannot disable a new one.
export function createImageViewerNativeInput(
  setEnabled: (enabled: boolean) => Promise<boolean>,
) {
  let serial = Promise.resolve()
  const owners = new Set<(enabled: boolean) => void>()
  function update(): void {
    serial = serial
      .then(async () => {
        const enabled = await setEnabled(owners.size > 0)
        for (const owner of owners) owner(enabled)
      })
      .catch(() => {
        for (const owner of owners) owner(false)
      })
  }
  return (onReady: (enabled: boolean) => void): (() => void) => {
    owners.add(onReady)
    update()
    return () => {
      owners.delete(onReady)
      update()
    }
  }
}
