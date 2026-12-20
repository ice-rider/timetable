import type { PortableDataset } from '@/entities/dataset'

export function DatasetSummaryCards({
  dataset,
  enteredHours,
}: {
  dataset: PortableDataset
  enteredHours: number
}) {
  return (
    <div className="dataset-summary">
      <SummaryCard value={dataset.groups.length} label="учебных групп" />
      <SummaryCard value={dataset.teachers.length} label="преподавателей" />
      <SummaryCard value={dataset.rooms.length} label="аудиторий" />
      <SummaryCard value={dataset.curriculum_items.length} label="строк нагрузки" />
      <SummaryCard
        value={enteredHours.toLocaleString('ru-RU')}
        label="академических часов / семестр"
      />
    </div>
  )
}

function SummaryCard({ value, label }: { value: number | string; label: string }) {
  return (
    <div className="dataset-summary-card">
      <strong>{value}</strong>
      <span>{label}</span>
    </div>
  )
}
