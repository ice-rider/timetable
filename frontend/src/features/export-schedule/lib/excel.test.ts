import ExcelJS from 'exceljs'
import { describe, expect, it } from 'vitest'
import type { Schedule } from '@/entities/schedule'
import { createStudentScheduleWorkbook, serializeScheduleExcel } from './excel.ts'

const schedule: Schedule = {
  id: 3,
  name: 'План весна',
  created_at: '2026-01-01T00:00:00Z',
  days: 1,
  periods_per_day: 2,
  periods: [
    { number: 1, starts_at: '08:30', ends_at: '10:00' },
    { number: 2, starts_at: '10:10', ends_at: '11:40' },
  ],
  lessons: [
    {
      id: 12,
      placed: true,
      day: 'MO',
      period: 1,
      parity: 'odd',
      discipline: 'Алгебра',
      kind: 'lecture',
      teacher: 'А. Примеров',
      audience: ['ГР-1'],
      room: 'А-101',
    },
    {
      id: 13,
      placed: true,
      day: 'MO',
      period: 1,
      parity: 'even',
      discipline: 'История',
      kind: 'seminar',
      teacher: 'И. Примеров',
      audience: ['ГР-1'],
      room: 'А-102',
    },
    {
      id: 14,
      placed: true,
      day: 'MO',
      period: 2,
      parity: 'every',
      discipline: 'Физика',
      kind: 'lab',
      teacher: 'В. Примеров',
      audience: ['ГР-2'],
    },
  ],
  placed: 3,
  hard_violations: 0,
  soft_penalty: 12,
}

describe('scheduleExcelExport', () => {
  it('creates one student-style worksheet per group', () => {
    const workbook = createStudentScheduleWorkbook(schedule)
    const sheet = workbook.getWorksheet('ГР-1')
    const secondGroupSheet = workbook.getWorksheet('ГР-2')

    expect(sheet).toBeDefined()
    expect(secondGroupSheet).toBeDefined()
    expect(workbook.worksheets).toHaveLength(2)
    expect(sheet!.getCell('A1').value).toBe('РАСПИСАНИЕ · План весна · ГР-1')
    expect(sheet!.getCell('F2').value).toBe('ГР-1')
    expect(sheet!.getCell('F3').value).toBe('Дисциплина')
    expect(sheet!.getCell('A4').value).toBe('ПОНЕДЕЛЬНИК')
    expect(sheet!.getCell('B4').value).toBe(1)
    expect(sheet!.getCell('C4').value).toBe('08-30')
    expect(sheet!.getCell('E4').value).toBe('I')
    expect(sheet!.getCell('F4').value).toBe('1 н. Алгебра')
    expect(sheet!.getCell('G4').value).toBe('Л')
    expect(sheet!.getCell('I4').value).toBe('А-101')
    expect(sheet!.getCell('E5').value).toBe('II')
    expect(sheet!.getCell('F5').value).toBe('2 н. История')
    expect(sheet!.getCell('F6').value).toBeNull()
    expect(secondGroupSheet!.getCell('F6').value).toBe('Физика')
    expect(secondGroupSheet!.getCell('G6').value).toBe('ЛР')
    expect(secondGroupSheet!.getCell('F4').value).toBeNull()
    expect(sheet!.pageSetup.orientation).toBe('landscape')
  })

  it('keeps whole-group and parallel subgroup lessons on the same sheet', () => {
    const lab = schedule.lessons[2]!
    const workbook = createStudentScheduleWorkbook({
      ...schedule,
      lessons: [
        schedule.lessons[0]!,
        {
          ...lab,
          audience: ['ГР-1 · п/г 1'],
          audience_members: [{ group: 'ГР-1', division: 'lab', part: 1 }],
        },
        { ...lab, id: 15, discipline: 'Химия', audience: ['ГР-1 · п/г 2'] },
      ],
    })

    expect(workbook.worksheets.map(({ name }) => name)).toEqual(['ГР-1'])
    expect(workbook.worksheets[0]!.getCell('F4').value).toBe('1 н. Алгебра')
    expect(workbook.worksheets[0]!.getCell('F6').value).toBe('Физика (п/г 1)\nХимия (п/г 2)')
  })

  it('produces an XLSX workbook that can be reopened', async () => {
    const data = await serializeScheduleExcel(schedule)
    const reopened = new ExcelJS.Workbook()
    await reopened.xlsx.load(data)

    expect(reopened.getWorksheet('ГР-1')?.getCell('F4').value).toBe('1 н. Алгебра')
    expect(reopened.getWorksheet('ГР-2')?.getCell('F6').value).toBe('Физика')
  })

  it('stores canonical escaped TTX in the hidden round-trip column, including reserved-all teams and places', async () => {
    const workbook = new ExcelJS.Workbook()
    await workbook.xlsx.load(
      await serializeScheduleExcel({
        ...schedule,
        name: 'План "весна" & лето',
        lessons: [
          {
            ...schedule.lessons[2]!,
            teacher: 'Руководитель',
            teacher_names: ['Руководитель', 'Ассистент'],
            teacher_mode: 'reserved_all',
            location_kind: 'shared_facility',
            place: 'Центр "Наука" & практика',
          },
        ],
      }),
    )

    const sheet = workbook.getWorksheet('ГР-2')!
    expect(sheet.getColumn(27).hidden).toBe(true)
    expect(sheet.getCell('AA1').value).toBe('TIMETABLE_TTX_ROUNDTRIP_V1')
    const records = [2, 3, 4, 5, 6, 7, 8, 9].map((row) =>
      JSON.parse(String(sheet.getCell(`AA${row}`).value)),
    )
    expect(records[0]).toMatchObject({ title: 'План "весна" & лето' })
    expect(records.at(-1)).toMatchObject({
      teachers: ['Руководитель', 'Ассистент'],
      place: 'shared_facility:Центр "Наука" & практика',
    })
    expect(String(sheet.getCell('H6').value)).toContain('все резервируют пару')
  })

  it('rejects round-trip rows that exceed Excel cell capacity', () => {
    expect(() =>
      createStudentScheduleWorkbook({
        ...schedule,
        lessons: [{ ...schedule.lessons[0]!, discipline: 'x'.repeat(32_768) }],
      }),
    ).toThrow('слишком велики для ячейки Excel')
  })

  it('refuses to export unplaced lessons as a complete student timetable', () => {
    expect(() =>
      createStudentScheduleWorkbook({
        ...schedule,
        lessons: [{ ...schedule.lessons[0]!, placed: false }],
      }),
    ).toThrow('не размещено занятий — 1')
  })
})

it('keeps exact weeks and linked blocks on the teaching calendar sheet', async () => {
  const base = schedule.lessons[0]!
  const workbook = new ExcelJS.Workbook()
  await workbook.xlsx.load(
    await serializeScheduleExcel({
      ...schedule,
      teaching_weeks: [1, 2, 5, 6, 9, 10, 13, 14],
      lessons: [
        { ...base, id: 1, duration: 2, weeks: [1, 5, 9, 13], alternating_with: 2 },
        { ...base, id: 2, duration: 2, weeks: [2, 6, 10, 14], alternating_with: 1 },
      ],
    }),
  )
  const sheet = workbook.getWorksheet('Учебные недели')!
  expect(sheet.getCell('B1').value).toBe('1, 2, 5, 6, 9, 10, 13, 14')
  expect(sheet.getCell('H3').value).toBe(2)
  expect(sheet.getCell('I3').value).toBe('1, 5, 9, 13')
  expect(sheet.getCell('L3').value).toBe(2)
  expect(sheet.getCell('I4').value).toBe('2, 6, 10, 14')
  expect(sheet.getCell('L4').value).toBe(1)
})
