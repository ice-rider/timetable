import { useState } from 'react'
import type { GapKind } from '../model/scheduleIssues.ts'
import type { MergedModel } from '../model/types.ts'
import { GapsSection } from './GapsSection.tsx'
import { ViolationList } from './ViolationList.tsx'

interface Props {
  model: MergedModel
  onOpenTeacher: (name: string) => void
  onOpenGroup: (name: string) => void
  onOpenRoom: (key: string) => void
}

type Tab = 'violations' | 'gaps'

const KIND_LABEL: Record<GapKind, string> = {
  group: 'Группы',
  subgroup: 'Окна подгрупп',
  teacher: 'Преподаватели',
  room: 'Кабинеты',
}

export function ViolationsPage({ model, onOpenTeacher, onOpenGroup, onOpenRoom }: Props) {
  const [tab, setTab] = useState<Tab>('violations')
  const [gapKind, setGapKind] = useState<GapKind>('group')

  return (
    <div className="space-y-4">
      <div className="issues-tabs no-print flex flex-wrap gap-1 border-b border-slate-200">
        <button
          type="button"
          onClick={() => setTab('violations')}
          className={
            'rounded-t px-4 py-1.5 text-sm ' +
            (tab === 'violations'
              ? 'bg-white font-medium text-slate-900 shadow-sm ring-1 ring-slate-200'
              : 'text-slate-600 hover:bg-white/60')
          }
        >
          Накладки ({model.violations.length})
        </button>
        <button
          type="button"
          onClick={() => setTab('gaps')}
          className={
            'rounded-t px-4 py-1.5 text-sm ' +
            (tab === 'gaps'
              ? 'bg-white font-medium text-slate-900 shadow-sm ring-1 ring-slate-200'
              : 'text-slate-600 hover:bg-white/60')
          }
        >
          Окна
        </button>
      </div>

      {tab === 'violations' && (
        <ViolationList
          model={model}
          onOpenTeacher={onOpenTeacher}
          onOpenGroup={onOpenGroup}
          onOpenRoom={onOpenRoom}
        />
      )}

      {tab === 'gaps' && (
        <div className="space-y-3">
          <div className="issues-tabs no-print flex flex-wrap gap-1">
            {(['group', 'subgroup', 'teacher', 'room'] as const).map((kind) => (
              <button
                key={kind}
                type="button"
                onClick={() => setGapKind(kind)}
                className={
                  'rounded px-3 py-1 text-sm ' +
                  (gapKind === kind
                    ? 'bg-slate-900 text-white'
                    : 'bg-slate-100 text-slate-700 hover:bg-slate-200')
                }
              >
                {KIND_LABEL[kind]}
              </button>
            ))}
          </div>
          <GapsSection
            model={model}
            kind={gapKind}
            onOpen={(name) => {
              if (gapKind === 'teacher') onOpenTeacher(name)
              else if (gapKind === 'group' || gapKind === 'subgroup') onOpenGroup(name)
              else onOpenRoom(name)
            }}
          />
        </div>
      )}
    </div>
  )
}
