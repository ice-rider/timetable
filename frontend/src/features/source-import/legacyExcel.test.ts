import { describe, expect, it } from 'vitest'
import { classifySource } from './classifySources'
import { hasLegacyWorkbook } from './legacyExcel'

// A tiny synthetic Compound File directory. Deliberately not a real data
// workbook: stream contents are irrelevant to document-type recognition.
function compoundDirectory(stream: string) {
  const bytes = new Uint8Array(1536)
  const v = new DataView(bytes.buffer)
  bytes.set([0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1])
  v.setUint16(26, 3, true)
  v.setUint16(28, 0xfffe, true)
  v.setUint16(30, 9, true)
  v.setUint16(32, 6, true)
  v.setUint32(44, 1, true)
  v.setUint32(48, 1, true)
  v.setUint32(68, 0xfffffffe, true)
  bytes.fill(0xff, 76, 512)
  v.setUint32(76, 0, true)
  v.setUint32(512, 0xfffffffd, true)
  v.setUint32(516, 0xfffffffe, true)
  v.setUint8(1024 + 66, 5)
  const entry = 1152
  for (let i = 0; i < stream.length; i++) v.setUint16(entry + 2 * i, stream.charCodeAt(i), true)
  v.setUint16(entry + 64, 2 * (stream.length + 1), true)
  v.setUint8(entry + 66, 2)
  v.setUint32(entry + 120, 64, true)
  return bytes
}

describe('legacy Excel recognition', () => {
  it('accepts a Workbook compound directory without using the filename or guessing its role', async () => {
    const input = new File([compoundDirectory('Workbook')], 'opaque')
    expect(await classifySource(input)).toMatchObject({
      format: 'Excel XLS',
      matches: [],
      options: expect.arrayContaining(['employment', 'councils', 'rooms', 'workload']),
      showHistory: true,
    })
  })

  it('rejects non-workbook OLE, an incomplete directory, and a cyclic directory', async () => {
    const fake = compoundDirectory('WordDocument')
    expect(await classifySource(new File([fake], 'renamed.xls'))).toMatchObject({
      matches: [],
      options: [],
      error: expect.any(String),
    })
    expect(hasLegacyWorkbook(compoundDirectory('Workbook').buffer.slice(0, 1200))).toBe(false)
    new DataView(fake.buffer).setUint32(516, 1, true)
    expect(hasLegacyWorkbook(fake.buffer)).toBe(false)
  })
})
