import type { useWorkspaceDataset } from '../model/useWorkspaceDataset.ts'
import { Metric } from './Metric.tsx'

type Props = Pick<ReturnType<typeof useWorkspaceDataset>, 'dataset' | 'demoStatus' | 'loadDemo'> & {
  busy: boolean
}

function pluralForm(count: number, one: string, few: string, many: string): string {
  const form = new Intl.PluralRules('ru').select(count)
  return form === 'one' ? one : form === 'few' ? few : many
}

export function DatasetSummaryPanel({ dataset, demoStatus, loadDemo, busy }: Props) {
  return (
    <div className="panel data-panel">
      <div className="panel-heading">
        <div>
          <span className="eyebrow">ВХОДНЫЕ ДАННЫЕ</span>
          <h2>Учебный набор</h2>
        </div>
        <span className="data-status">{dataset.isError ? 'Ошибка' : 'Подключено'}</span>
      </div>
      {dataset.isPending ? (
        <p className="muted">Загружаем справочники…</p>
      ) : dataset.isError ? (
        <p className="error">{dataset.error.message}</p>
      ) : (
        <>
          <div className="data-metrics">
            <Metric
              value={dataset.data.groups}
              label={pluralForm(dataset.data.groups, 'группа', 'группы', 'групп')}
            />
            <Metric
              value={dataset.data.teachers}
              label={pluralForm(
                dataset.data.teachers,
                'преподаватель',
                'преподавателя',
                'преподавателей',
              )}
            />
            <Metric
              value={dataset.data.rooms}
              label={pluralForm(dataset.data.rooms, 'аудитория', 'аудитории', 'аудиторий')}
            />
            <Metric
              value={dataset.data.lessons}
              label={`${pluralForm(dataset.data.lessons, 'занятие', 'занятия', 'занятий')} в плане`}
            />
          </div>
          <div className="data-footnote">
            <span className="status-dot" />
            Данные берутся из справочников и учебного плана системы
          </div>
        </>
      )}
      {demoStatus.data?.enabled && (
        <div className="demo-load">
          <div>
            <strong>Синтетический вуз для теста</strong>
            <span>Заменит справочники, учебный план и сохранённые расписания</span>
          </div>
          <button
            className="quiet-button"
            disabled={busy || loadDemo.isPending}
            onClick={() => {
              if (
                window.confirm(
                  'Заменить текущие справочники, учебный план и сохранённые расписания синтетическим набором? Учётные записи и журнал действий сохранятся.',
                )
              ) {
                loadDemo.mutate()
              }
            }}
          >
            {loadDemo.isPending ? 'Загружаем…' : 'Загрузить демо-данные'}
          </button>
        </div>
      )}
      {demoStatus.isError && <p className="error">{demoStatus.error.message}</p>}
      {loadDemo.isError && <p className="error">{loadDemo.error.message}</p>}
    </div>
  )
}
