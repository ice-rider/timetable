import type { DatasetFormProps, TeacherDraft } from '../../model/drafts.ts'

export function TeacherForm({
  value: teacher,
  onChange: setTeacher,
  onSubmit: addTeacher,
}: DatasetFormProps<TeacherDraft>) {
  return (
    <form className="dataset-entry" onSubmit={addTeacher}>
      <div className="entry-heading">
        <span className="entry-icon">02</span>
        <div>
          <h3>Добавить преподавателя</h3>
          <p>Ключ будет создан автоматически.</p>
        </div>
      </div>
      <label>
        Фамилия, имя, отчество
        <input
          required
          placeholder="Иванов Иван Иванович"
          value={teacher.full_name}
          onChange={(e) => setTeacher({ ...teacher, full_name: e.target.value })}
        />
      </label>
      <label>
        Краткое имя <span className="optional">необязательно</span>
        <input
          placeholder="Иванов И.И."
          value={teacher.short_name}
          onChange={(e) => setTeacher({ ...teacher, short_name: e.target.value })}
        />
      </label>
      <button className="primary-button" type="submit">
        Добавить преподавателя <span aria-hidden="true">＋</span>
      </button>
    </form>
  )
}
