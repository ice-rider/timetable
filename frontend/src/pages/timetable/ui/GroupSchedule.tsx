import { useState } from 'react'
import { SubgroupView } from '@/shared/ui/subgroup-view'
import type { SubgroupMode } from '@/shared/ui/subgroup-view/model.ts'
import { groupWeek, type ParityTab } from '../model/schedule.ts'
import type { MergedModel } from '../model/types.ts'
import type { ScheduleOrientation } from '../model/viewPreferences.ts'
import { ScheduleGrid } from './ScheduleGrid.tsx'

export function GroupSchedule({
  model,
  group,
  tab,
  dense,
  layout,
}: {
  model: MergedModel
  group: string
  tab: ParityTab
  dense: boolean
  layout: ScheduleOrientation
}) {
  const [mode, setMode] = useState<SubgroupMode>('standard')
  const hasSubgroups = model.lessons.some((lesson) =>
    lesson.audience.some(
      (member) => member.group === group && (member.subgroup === 1 || member.subgroup === 2),
    ),
  )
  return (
    <>
      {hasSubgroups && <SubgroupView mode={mode} onChange={setMode} />}
      <ScheduleGrid
        week={groupWeek(model, group, tab, hasSubgroups ? mode : 'standard')}
        violated={model.violatedLessons}
        variant="group"
        tab={tab}
        dense={dense}
        layout={layout}
      />
    </>
  )
}
