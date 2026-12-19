import ExcelJS from 'exceljs'
import { describe, expect, it } from 'vitest'
import { classifySource } from './classifySources'

async function workbook(name: string, sheetName: string, headers: string[]) {
  const book = new ExcelJS.Workbook()
  book.addWorksheet(sheetName).addRow(headers)
  const bytes = new Uint8Array(await book.xlsx.writeBuffer())
  return new File([bytes], name)
}

describe('bulk source classification', () => {
  it('distinguishes content with identical workbook names', async () => {
    const rooms = await workbook('данные.xlsx', 'Лист 1', ['Корпус', 'Номер аудитории'])
    const staff = await workbook('данные.xlsx', 'Лист 1', ['Ф.И.О.', 'Должность'])
    expect((await classifySource(rooms)).matches).toEqual(['rooms'])
    expect((await classifySource(staff)).matches).toEqual(['employment'])
  })

  it('does not silently prefer conflicting name and structure hints', async () => {
    const file = await workbook('нагрузка.xlsx', 'Лист 1', ['Корпус', 'Номер аудитории'])
    expect((await classifySource(file)).matches).toEqual(['workload', 'rooms'])
  })

  it('distinguishes JSON formats and rejects invalid files', async () => {
    const files = [
      new File(['{"key":"test","weeks":[]}'], 'data.json'),
      new File(['{"external_teacher_keys":[],"windows":[]}'], 'data.json'),
      new File(['{'], 'data.json'),
      new File(['!'], 'data.xlsx'),
      new File(['!'], 'data.txt'),
    ]
    const results = await Promise.all(files.map(classifySource))
    expect(results.slice(0, 2).map((result) => result.matches)).toEqual([
      ['calendar'],
      ['external-windows'],
    ])
    expect(results.slice(2).every((result) => result.error && result.options.length === 0)).toBe(
      true,
    )
  })
})
