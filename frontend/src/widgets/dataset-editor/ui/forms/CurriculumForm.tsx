import { projectHours, type LessonKind, type PortableDataset } from '@/entities/dataset'
import type { CurriculumDraft, DatasetFormProps } from '../../model/drafts.ts'

function pairWord(count: number): string {
  const remainder = count % 100
  if (remainder >= 11 && remainder <= 14) return 'пар'
  switch (count % 10) {
    case 1:
      return 'пара'
    case 2:
    case 3:
    case 4:
      return 'пары'
    default:
      return 'пар'
  }
}

type CurriculumFormProps = DatasetFormProps<CurriculumDraft> & {
  dataset: Pick<
    PortableDataset,
    'semester_weeks' | 'disciplines' | 'groups' | 'teachers' | 'room_types'
  >
  onSemesterWeeksChange: (weeks: number) => void
}

export function CurriculumForm({
  value: item,
  onChange: setItem,
  onSubmit: addCurriculumItem,
  dataset,
  onSemesterWeeksChange,
}: CurriculumFormProps) {
  const projection = projectHours(item.semester_hours, dataset.semester_weeks)
  return (
    <form className="dataset-entry workload-form" onSubmit={addCurriculumItem}>
      <div className="entry-heading">
        <span className="entry-icon">05</span>
        <div>
          <h3>Добавить строку учебной нагрузки</h3>
          <p>Часы указываются за весь семестр отдельно для каждого вида занятий.</p>
        </div>
      </div>
      <div className="form-pair">
        <label>
          Семестр, учебных недель
          <input
            required
            type="number"
            min="1"
            max="52"
            value={dataset.semester_weeks}
            onChange={(e) => onSemesterWeeksChange(Number(e.target.value))}
          />
        </label>
        <label>
          Часов за семестр
          <input
            required
            type="number"
            min="1"
            max={40 * dataset.semester_weeks}
            value={item.semester_hours}
            onChange={(e) => setItem({ ...item, semester_hours: Number(e.target.value) })}
          />
        </label>
      </div>
      <div className="form-pair">
        <label>
          Дисциплина
          <select
            required
            value={item.discipline}
            onChange={(e) => setItem({ ...item, discipline: e.target.value })}
          >
            <option value="">Выберите дисциплину</option>
            {dataset.disciplines.map((entry) => (
              <option key={entry.key} value={entry.key}>
                {entry.name}
              </option>
            ))}
          </select>
        </label>
        <label>
          Группа
          <select
            required
            value={item.group}
            onChange={(e) => setItem({ ...item, group: e.target.value })}
          >
            <option value="">Выберите группу</option>
            {dataset.groups.map((entry) => (
              <option key={entry.key} value={entry.key}>
                {entry.key}
              </option>
            ))}
          </select>
        </label>
      </div>
      <div className="form-pair">
        <label>
          Вид занятий
          <select
            value={item.kind}
            onChange={(e) => setItem({ ...item, kind: e.target.value as LessonKind })}
          >
            <option value="lecture">Лекции</option>
            <option value="seminar">Практические занятия</option>
            <option value="lab">Лабораторные занятия</option>
          </select>
        </label>
        <label>
          Преподаватель
          <select
            required
            value={item.teacher}
            onChange={(e) => setItem({ ...item, teacher: e.target.value })}
          >
            <option value="">Выберите преподавателя</option>
            {dataset.teachers.map((entry) => (
              <option key={entry.key} value={entry.key}>
                {entry.full_name}
              </option>
            ))}
          </select>
        </label>
      </div>
      <label>
        Тип аудитории
        <select
          value={item.room_type}
          onChange={(e) => setItem({ ...item, room_type: e.target.value })}
        >
          {dataset.room_types.map((entry) => (
            <option key={entry.code} value={entry.code}>
              {entry.name}
            </option>
          ))}
        </select>
      </label>
      <div className="hour-projection">
        <strong>
          {projection.weeklyCount > 0
            ? `${projection.weeklyCount} ${pairWord(projection.weeklyCount)} в неделю`
            : `${projection.biweeklyCount} пара через неделю`}
        </strong>
        <span>Для генератора · {projection.scheduledHours} акад. ч. за семестр</span>
      </div>
      <button className="primary-button" type="submit">
        Добавить нагрузку <span aria-hidden="true">＋</span>
      </button>
      <small>
        Лекции, практику и лабораторные добавляйте отдельными строками — у каждого вида может быть
        свой преподаватель.
      </small>
    </form>
  )
}
