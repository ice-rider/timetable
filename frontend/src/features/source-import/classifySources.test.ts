import { blankDataset } from '@/entities/dataset'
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
    const staff = await workbook('данные.xlsx', 'Лист 1', [
      'Ф.И.О.',
      'Должность по совместительству',
      'Основная должность',
      'Ставка (основная)',
    ])
    expect((await classifySource(rooms)).matches).toEqual(['rooms'])
    expect((await classifySource(staff)).matches).toEqual(['employment'])
  })

  it('recognizes institutional room and spelled-out OFP headings', async () => {
    const catalogue = await workbook('renamed.xlsx', 'Лист', [
      'Название',
      'Здание',
      'Тип учебного помещения',
      'Состояние',
      'Вместимость',
    ])
    const unrelated = await workbook('renamed.xlsx', 'Лист', ['Название', 'Здание'])
    const ofp = await workbook('renamed.xlsx', 'Лист', [
      'Группа',
      'Расписание на «Общая физическая подготовка»',
    ])
    expect((await classifySource(catalogue)).matches).toEqual(['rooms'])
    expect((await classifySource(unrelated)).matches).toEqual([])
    expect((await classifySource(ofp)).matches).toEqual(['ofp'])
  })

  it('does not let the filename override the workbook structure', async () => {
    const file = await workbook('нагрузка.xlsx', 'Лист 1', ['Корпус', 'Номер аудитории'])
    expect((await classifySource(file)).matches).toEqual(['rooms'])
  })

  it('sniffs randomized extensions or no extension and distinguishes competing column matches', async () => {
    const both = new ExcelJS.Workbook()
    both.addWorksheet('A').addRow(['Поток', 'Строки'])
    both.addWorksheet('B').addRow(['Корпус', 'Номер аудитории'])
    const file = new File([new Uint8Array(await both.xlsx.writeBuffer())], 'source.json')
    expect((await classifySource(file)).matches).toEqual(['workload', 'rooms'])
    expect(
      await classifySource(new File(['{"key":"fall","weeks":[1]}'], 'no-extension')),
    ).toMatchObject({ format: 'JSON', matches: ['calendar'] })
  })

  it('routes full dumps and identifies a likely historical workbook without assigning it', async () => {
    expect(
      await classifySource(new File([JSON.stringify(blankDataset('Synthetic'))], 'dump.xlsx')),
    ).toMatchObject({ destination: 'dataset', matches: [] })
    expect(
      await classifySource(new File(['{"format":"timetable-dataset","version":1}'], 'dump')),
    ).toMatchObject({ error: expect.any(String), options: [] })
    const historical = await workbook('data', 'Лист 1', ['Группа', 'День', 'Пара', 'Дисциплина'])
    expect(await classifySource(historical)).toMatchObject({ destination: 'history', matches: [] })
  })

  it('does not mistake generic timetable headings for a Tandem workload export', async () => {
    const timetable = await workbook('schedule.xlsx', 'Лист', ['Дисциплина', 'Группа', 'Лекции'])
    expect(await classifySource(timetable)).toMatchObject({ matches: [], showHistory: true })
  })

  it('continues reading room headers after a merged area with an empty master', async () => {
    const book = new ExcelJS.Workbook()
    const sheet = book.addWorksheet('Лист')
    sheet.mergeCells('B1:C1')
    sheet.getRow(2).values = ['Корпус', 'Номер аудитории']
    const bytes = new Uint8Array(await book.xlsx.writeBuffer())
    expect(await classifySource(new File([bytes], 'renamed.xlsx'))).toMatchObject({
      matches: ['rooms'],
    })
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
