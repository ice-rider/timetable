export function parseElapsedSeconds(elapsed: string): number | undefined {
  const parts = [...elapsed.matchAll(/(\d+(?:\.\d+)?)(ms|us|µs|ns|h|m|s)/g)]
  if (!parts.length || parts.map(([part]) => part).join('') !== elapsed) return undefined
  const secondsPerUnit: Record<string, number> = {
    h: 3600,
    m: 60,
    s: 1,
    ms: 0.001,
    us: 0.000001,
    µs: 0.000001,
    ns: 0.000000001,
  }
  let total = 0
  for (const part of parts) {
    const amount = part[1]
    const unit = part[2]
    if (amount === undefined || unit === undefined || secondsPerUnit[unit] === undefined)
      return undefined
    total += Number(amount) * secondsPerUnit[unit]
  }
  return total
}

export function formatDuration(seconds: number): string {
  const total = Math.max(0, Math.floor(seconds))
  const minutes = Math.floor(total / 60)
  const remainder = total % 60
  if (minutes === 0) return `${remainder} сек`
  return `${minutes} мин ${remainder.toString().padStart(2, '0')} сек`
}
