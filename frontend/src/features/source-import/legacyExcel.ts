const signature = [0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1]
const endOfChain = 0xfffffffe
const free = 0xffffffff

export function hasCompoundFileSignature(bytes: Uint8Array) {
  return signature.every((value, index) => bytes[index] === value)
}

// Recognize the Excel Workbook/Book stream in a bounded Compound File
// Directory. This does not parse BIFF records or guess which importer fits.
export function hasLegacyWorkbook(buffer: ArrayBuffer): boolean {
  const b = new DataView(buffer)
  if (b.byteLength < 1536 || !hasCompoundFileSignature(new Uint8Array(buffer, 0, 8))) return false
  const major = b.getUint16(26, true)
  const shift = b.getUint16(30, true)
  if (
    (major !== 3 && major !== 4) ||
    shift !== (major === 3 ? 9 : 12) ||
    b.getUint16(28, true) !== 0xfffe ||
    b.getUint16(32, true) !== 6
  )
    return false
  const size = 1 << shift
  const sectors = b.byteLength / size - 1
  if (!Number.isInteger(sectors) || sectors < 2) return false
  const offset = (index: number) => (index + 1) * size
  const valid = (index: number) => index >= 0 && index < sectors
  const expected = b.getUint32(44, true)
  const difatCount = b.getUint32(72, true)
  if (!expected || expected > Math.ceil((sectors * 4) / size) || difatCount > 16) return false
  const fat: number[] = []
  const used = new Set<number>()
  const collect = (index: number) => {
    if (index === free) return true
    if (!valid(index) || used.has(index) || fat.length >= expected) return false
    fat.push(index)
    used.add(index)
    return true
  }
  for (let i = 76; i < 512; i += 4) if (!collect(b.getUint32(i, true))) return false
  let difat = b.getUint32(68, true)
  for (let i = 0; i < difatCount; i++) {
    if (!valid(difat) || used.has(difat)) return false
    used.add(difat)
    const start = offset(difat)
    for (let j = 0; j < size - 4; j += 4) if (!collect(b.getUint32(start + j, true))) return false
    difat = b.getUint32(start + size - 4, true)
  }
  if (fat.length !== expected || (difatCount && difat !== endOfChain)) return false
  const chain = new Set<number>()
  let dir = b.getUint32(48, true)
  let remaining = 2048
  let first = true
  while (valid(dir) && !used.has(dir) && !chain.has(dir) && remaining > 0) {
    chain.add(dir)
    const start = offset(dir)
    const count = Math.min(size / 128, remaining)
    for (let i = 0; i < count; i++) {
      remaining--
      const entry = start + i * 128
      const kind = b.getUint8(entry + 66)
      if (first && kind !== 5) return false
      first = false
      if (kind !== 2) continue
      const length = b.getUint16(entry + 64, true)
      if (length !== 18 && length !== 10) continue
      if (b.getUint16(entry + length - 2, true) !== 0) continue
      let name = ''
      for (let j = 0; j < length - 2; j += 2)
        name += String.fromCharCode(b.getUint16(entry + j, true))
      const streamSize = b.getUint32(entry + 120, true)
      if (
        (name.toLowerCase() === 'workbook' || name.toLowerCase() === 'book') &&
        streamSize > 0 &&
        streamSize <= buffer.byteLength &&
        b.getUint32(entry + 124, true) === 0
      )
        return true
    }
    const entriesPerFAT = size / 4
    const table = fat[Math.floor(dir / entriesPerFAT)]
    if (table === undefined) return false
    dir = b.getUint32(offset(table) + (dir % entriesPerFAT) * 4, true)
  }
  return false
}
