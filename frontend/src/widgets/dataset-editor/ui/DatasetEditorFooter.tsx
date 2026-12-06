import type { PortableDataset } from '@/entities/dataset'

export function DatasetEditorFooter({
  dataset,
  busy,
  applyDataset,
}: {
  dataset: PortableDataset
  busy: boolean
  applyDataset: () => Promise<void>
}) {
  return (
    <footer className="dataset-editor-footer">
      <span>
        {dataset.groups.length} групп · {dataset.teachers.length} преподавателей ·{' '}
        {dataset.rooms.length} аудиторий · {dataset.curriculum_items.length} строк нагрузки
      </span>
      <button
        className="primary-button"
        disabled={
          busy ||
          !dataset.groups.length ||
          !dataset.teachers.length ||
          !dataset.rooms.length ||
          !dataset.curriculum_items.length
        }
        onClick={() => void applyDataset()}
      >
        {busy ? 'Загружаем набор…' : 'Проверить и загрузить набор'}
        {!busy && <span aria-hidden="true"> →</span>}
      </button>
    </footer>
  )
}
