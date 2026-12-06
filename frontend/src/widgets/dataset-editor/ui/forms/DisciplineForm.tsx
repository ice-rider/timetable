import type { DatasetFormProps, DisciplineDraft } from '../../model/drafts.ts'

export function DisciplineForm({
  value: discipline,
  onChange: setDiscipline,
  onSubmit: addDiscipline,
}: DatasetFormProps<DisciplineDraft>) {
  return (
    <form className="dataset-entry" onSubmit={addDiscipline}>
      <div className="entry-heading">
        <span className="entry-icon">03</span>
        <div>
          <h3>Добавить дисциплину</h3>
          <p>Например, «Социология» или «Математический анализ».</p>
        </div>
      </div>
      <label>
        Название дисциплины
        <input
          required
          placeholder="Социология"
          value={discipline.name}
          onChange={(e) => setDiscipline({ name: e.target.value })}
        />
      </label>
      <button className="primary-button" type="submit">
        Добавить дисциплину <span aria-hidden="true">＋</span>
      </button>
    </form>
  )
}
