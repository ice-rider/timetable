import type { summarizeHours, PortableDataset } from '@/entities/dataset'

export function DatasetSummaryPanel({
  dataset,
  totals,
}: {
  dataset: PortableDataset
  totals: ReturnType<typeof summarizeHours>
}) {
  return (
    <aside className="dataset-side-panel">
      <div className="side-panel-heading">
        <span className="eyebrow">СВОДКА</span>
        <strong>Набор данных</strong>
      </div>
      <div className="side-metric">
        <span>Семестр</span>
        <b>{dataset.semester_weeks} недель</b>
      </div>
      <div className="side-metric">
        <span>Введено часов</span>
        <b>{totals.enteredHours.toLocaleString('ru-RU')} акад. ч.</b>
      </div>
      <div className="side-metric">
        <span>Для генератора</span>
        <b>{totals.scheduledHours.toLocaleString('ru-RU')} акад. ч.</b>
      </div>
      <div className="side-metric">
        <span>Средняя нагрузка</span>
        <b>
          {(totals.weeklyHours / Math.max(dataset.groups.length, 1)).toFixed(1)} ч. / группа / нед.
        </b>
      </div>
      <p className="side-note">
        Пара длится 90 минут и равна двум академическим часам. Нечётные остатки округляются до
        ближайшей частоты, которую поддерживает расписание.
      </p>
      {dataset.source_notes?.length ? (
        <details className="source-notes">
          <summary>Примечания к исходному набору</summary>
          {dataset.source_notes.map((note) => (
            <p key={note}>{note}</p>
          ))}
        </details>
      ) : null}
    </aside>
  )
}
