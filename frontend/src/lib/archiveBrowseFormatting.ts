export function formatArchiveBytes(value: number): string {
  if (!Number.isFinite(value) || value <= 0) {
    return '0 bytes'
  }
  const units = ['bytes', 'KiB', 'MiB', 'GiB', 'TiB']
  let current = value
  let unitIndex = 0
  while (current >= 1024 && unitIndex < units.length - 1) {
    current /= 1024
    unitIndex += 1
  }
  if (unitIndex === 0) {
    return `${Math.round(current)} ${units[unitIndex]}`
  }
  return `${current >= 10 ? current.toFixed(1) : current.toFixed(2)} ${units[unitIndex]}`
}
