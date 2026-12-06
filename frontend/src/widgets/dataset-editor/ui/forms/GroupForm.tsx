import type { DatasetFormProps, GroupDraft } from '../../model/drafts.ts'

export function GroupForm({
  value: group,
  onChange: setGroup,
  onSubmit: addGroup,
}: DatasetFormProps<GroupDraft>) {
  return (
    <form className="dataset-entry" onSubmit={addGroup}>
      <div className="entry-heading">
        <span className="entry-icon">01</span>
        <div>
          <h3>Добавить учебную группу</h3>
          <p>Курс и число студентов нужны для оценки размера потока.</p>
        </div>
      </div>
      <label>
        Шифр группы
        <input
          required
          placeholder="Б26-071-1"
          value={group.key}
          onChange={(e) => setGroup({ ...group, key: e.target.value })}
        />
      </label>
      <div className="form-pair">
        <label>
          Курс
          <input
            required
            type="number"
            min="0"
            max="6"
            value={group.course}
            onChange={(e) => setGroup({ ...group, course: Number(e.target.value) })}
          />
        </label>
        <label>
          Студентов
          <input
            required
            type="number"
            min="1"
            value={group.size}
            onChange={(e) => setGroup({ ...group, size: Number(e.target.value) })}
          />
        </label>
      </div>
      <button className="primary-button" type="submit">
        Добавить группу <span aria-hidden="true">＋</span>
      </button>
    </form>
  )
}
