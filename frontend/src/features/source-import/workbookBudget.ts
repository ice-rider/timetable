// Excel readers inflate XML before exposing rows. Inspect the central directory
// first so the browser can keep the rest of a mixed upload responsive.
// OOXML books within the upload limit don't require split media or ZIP64.
const MiB = 1024 * 1024
export function workbookFitsBudget(buffer: ArrayBuffer) {
  const v = new DataView(buffer)
  for (let end = v.byteLength - 22; end >= Math.max(0, v.byteLength - 65_557); end--) {
    if (
      v.getUint32(end, true) !== 0x06054b50 ||
      end + 22 + v.getUint16(end + 20, true) !== v.byteLength
    )
      continue
    const count = v.getUint16(end + 10, true)
    const start = v.getUint32(end + 16, true)
    if (
      !count ||
      count > 2000 ||
      count !== v.getUint16(end + 8, true) ||
      v.getUint16(end + 4, true) !== 0 ||
      v.getUint16(end + 6, true) !== 0 ||
      start + v.getUint32(end + 12, true) !== end
    )
      return false
    let total = 0
    let offset = start
    for (let i = 0; i < count; i++) {
      if (offset + 46 > end || v.getUint32(offset, true) !== 0x02014b50) return false
      const expanded = v.getUint32(offset + 24, true)
      const compressed = v.getUint32(offset + 20, true)
      const header = v.getUint32(offset + 42, true)
      const flags = v.getUint16(offset + 8, true)
      total += expanded
      if (expanded > 48 * MiB || total > 96 * MiB || flags & 1 || header + 30 > start) return false
      const localData =
        header + 30 + v.getUint16(header + 26, true) + v.getUint16(header + 28, true)
      if (v.getUint32(header, true) !== 0x04034b50 || localData + compressed > start) return false
      offset +=
        46 +
        v.getUint16(offset + 28, true) +
        v.getUint16(offset + 30, true) +
        v.getUint16(offset + 32, true)
    }
    return offset === end
  }
  return false
}
