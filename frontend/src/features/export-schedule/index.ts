import type { Schedule } from '@/entities/schedule'
export { downloadSchedule, serializeSchedule } from './lib/ttx.ts'
// Keep the large spreadsheet library off the initial dispatcher route.
export async function downloadScheduleExcel(schedule: Schedule): Promise<void> {
  const excel = await import('./lib/excel.ts')
  return excel.downloadScheduleExcel(schedule)
}
