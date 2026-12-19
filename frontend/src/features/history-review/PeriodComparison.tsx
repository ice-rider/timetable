import { useMemo, useState, type FormEvent } from 'react'
import type { Schedule } from '@/entities/schedule'
import type { HistoryMatch } from './api/history'
import { comparePeriod, type PeriodSelection } from './comparePeriod'

type Cycle = 'odd' | 'even'

export function PeriodComparison({
  matches,
  schedule,
}: {
  matches: HistoryMatch[]
  schedule: Schedule
}) {
  const teachingWeeks = schedule.teaching_weeks ?? []
  const [sourceKind, setSourceKind] = useState<'dated' | 'weekly'>('dated')
  const [sameGrid, setSameGrid] = useState(false)
  const [selection, setSelection] = useState<PeriodSelection | null>(null)
  const result = useMemo(
    () => (selection ? comparePeriod(matches, schedule, selection) : null),
    [matches, schedule, selection],
  )

  function compare(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const fields = new FormData(event.currentTarget)
    const str = (key: string) => String(fields.get(key) ?? '')
    const bool = (key: string) => fields.has(key)
    const cycle = (key: string): Cycle => (str(key) === 'even' ? 'even' : 'odd')
    setSelection({
      source:
        sourceKind === 'dated'
          ? { type: 'dated', monday: str('sourceMonday') }
          : { type: 'weekly', cycle: cycle('sourceCycle'), blankIsEvery: bool('blankIsEvery') },
      target: teachingWeeks.length
        ? { type: 'dated', week: Number(str('targetWeek')) }
        : { type: 'weekly', cycle: cycle('targetCycle') },
      sameNumbering: sameGrid,
      periodMap: str('periodMap'),
      singlePeriodWhenUnknown: bool('singlePeriod'),
      fullSource: bool('fullSource'),
      junior: str('junior'),
      masters: str('masters'),
      sharedRoomCatalogue: bool('sharedRooms'),
      rooms: str('rooms'),
      teacherDepartments: str('teacherDepartments'),
    })
  }

  return (
    <details className="period-comparison">
      <summary>Сравнить показатели за выбранные периоды</summary>
      <p>
        Периоды связываются только по вашему выбору. Учитываются подтверждённые вручную совпадения
        той же версии набора. Сравнение двух периодов не подтверждает полноту семестра.
      </p>
      <form className="period-comparison-form" onSubmit={compare}>
        <fieldset>
          <legend>Периоды и сетка пар</legend>
          <label>
            Период исторического источника
            <select
              value={sourceKind}
              onChange={(event) =>
                setSourceKind(event.target.value === 'weekly' ? 'weekly' : 'dated')
              }
            >
              <option value="dated">Фактические даты одной недели</option>
              <option value="weekly">Одна чётность недельного шаблона</option>
            </select>
          </label>
          {sourceKind === 'dated' ? (
            <label>
              Понедельник исторической недели <input required name="sourceMonday" type="date" />
            </label>
          ) : (
            <>
              <CycleField name="sourceCycle" label="Чётность источника" />
              <label className="period-comparison-check">
                <input name="blankIsEvery" type="checkbox" /> Пустая чётность источника означает
                «каждую неделю»
              </label>
            </>
          )}
          {teachingWeeks.length ? (
            <label>
              Фактическая учебная неделя сохранённого варианта
              <select name="targetWeek" required defaultValue="">
                <option value="">Выберите неделю</option>
                {teachingWeeks.map((week) => (
                  <option key={week} value={week}>
                    Неделя {week}
                  </option>
                ))}
              </select>
            </label>
          ) : (
            <CycleField name="targetCycle" label="Чётность сохранённого недельного шаблона" />
          )}
          <label className="period-comparison-check">
            <input
              type="checkbox"
              checked={sameGrid}
              onChange={(event) => setSameGrid(event.target.checked)}
            />
            Номера пар совпадают по смыслу в обеих сетках
          </label>
          {!sameGrid && (
            <label>
              Соответствие пар: старый номер = новый номер, по одному в строке
              <textarea name="periodMap" required rows={3} placeholder={'1=1\n2=3'} />
            </label>
          )}
          <label className="period-comparison-check">
            <input name="singlePeriod" type="checkbox" /> Строка без времени окончания точно
            занимает одну пару
          </label>
          <label className="period-comparison-check">
            <input name="fullSource" type="checkbox" /> Подтверждаю полный охват занятий выбранного
            источника за этот период
          </label>
        </fieldset>
        <fieldset>
          <legend>Подтверждённые группы и справочники (необязательно)</legend>
          <p>
            Категории задаются по названиям групп из сопоставления, без выводов из номера группы.
            Укажите только известные значения. Отсутствие связи не считается нарушением.
          </p>
          <label>
            Очные бакалавры и специалисты 1–3 курса
            <textarea name="junior" rows={2} placeholder="Группа А, Группа Б" />
          </label>
          <label>
            Очные магистры
            <textarea name="masters" rows={2} placeholder="Группа В" />
          </label>
          <label className="period-comparison-check">
            <input name="sharedRooms" type="checkbox" /> Названия физических кабинетов из обоих
            вариантов относятся к одному справочнику
          </label>
          <label>
            Кабинет | корпус | кафедры через запятую
            <textarea name="rooms" rows={3} placeholder="101 | Главный | ИТ, Математика" />
          </label>
          <label>
            Имя преподавателя | кафедра. Без однофамильцев с неясной идентичностью
            <textarea name="teacherDepartments" rows={3} placeholder="Имя Фамилия | ИТ" />
          </label>
        </fieldset>
        <button type="submit" className="quiet-button">
          Рассчитать показатели
        </button>
      </form>
      {result?.error && <p role="alert">{result.error}</p>}
      {result && !result.error && selection && (
        <div aria-live="polite">
          <p>
            Исторический период:{' '}
            {selection.source.type === 'dated'
              ? `неделя с ${selection.source.monday}`
              : `шаблон, ${cycleName(selection.source.cycle)}`}
            . Сохранённый вариант:{' '}
            {selection.target.type === 'dated'
              ? `учебная неделя № ${selection.target.week}`
              : `шаблон, ${cycleName(selection.target.cycle)}`}
            .{' '}
            {selection.fullSource
              ? 'Полнота источника подтверждена вручную.'
              : 'Полнота источника не подтверждена.'}
          </p>
          <p>
            Сопоставлено {result.coverage.matched} уникальных занятий из{' '}
            {result.coverage.knownPeriodRows} строк выбранного периода (
            {result.coverage.totalSource} строк всего); в сохранённом варианте на период приходится{' '}
            {result.coverage.targetKnown} занятий. Длительность известна в обоих вариантах у{' '}
            {result.coverage.durationsKnown} из {result.coverage.matched}. Совпадение состава групп
            и преподавателей подтверждается у {result.coverage.identitiesKnown} из{' '}
            {result.coverage.matched}.
          </p>
          <p>
            Вне периода: {result.coverage.outside}; исторический период неизвестен:{' '}
            {result.coverage.unknownSourcePeriod}; не подтверждены: {result.coverage.unconfirmed};{' '}
            другой набор: {result.coverage.differentDataset}; нет в сохранённом периоде:{' '}
            {result.coverage.targetUnavailable}; не сопоставлено время:{' '}
            {result.coverage.unknownSlot}; повторы строк: {result.coverage.duplicates};
            противоречивые совпадения: {result.coverage.ambiguous}. У{' '}
            {result.coverage.targetUnknown} записей сохранённого варианта нет достаточных данных для
            определения периода.
          </p>
          {!result.comparable && (
            <p>
              Нет данных для сопоставления выбранных периодов. Пустая выборка не означает нулевого
              результата.
            </p>
          )}
          {!result.complete && (
            <p>
              Окна, свободные дни и переходы по полному периоду не рассчитаны: нет подтверждённого
              полного охвата, однозначного состава или длительности. Остальные результаты относятся
              только к показанным выборкам.
            </p>
          )}
          {result.comparable && (
            <>
              <p>
                Окна — пустые пары между первой и последней парой дня. Стабильность кабинетов внутри
                периода — доля занятий в самом частом кабинете для той же группы, дисциплины и вида
                занятия при двух и более сопоставимых занятиях. Пары преподавателя считаются по
                занятым слотам, без повторного счёта потока.
              </p>
              <div
                className="period-comparison-table"
                role="region"
                tabIndex={0}
                aria-label="Таблица показателей двух периодов"
              >
                <table>
                  <thead>
                    <tr>
                      <th scope="col">Показатель</th>
                      <th scope="col">Источник</th>
                      <th scope="col">Сохранённый вариант</th>
                    </tr>
                  </thead>
                  <tbody>
                    {result.metrics.map((measure) => (
                      <tr key={measure.id}>
                        <th scope="row">{measure.label}</th>
                        <td>{describe(measure.before, measure.unit)}</td>
                        <td>{describe(measure.after, measure.unit)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              {!!result.coverage.uncategorizedGroups && (
                <p>
                  Без указанной категории: {result.coverage.uncategorizedGroups} сочетаний «группа —
                  занятие»; в критерии 1–4 и 6–7 они не включены.
                </p>
              )}
            </>
          )}
        </div>
      )}
    </details>
  )
}

const cycleName = (cycle: Cycle) => (cycle === 'odd' ? 'нечётная' : 'чётная')

function CycleField({ name, label }: { name: string; label: string }) {
  return (
    <label>
      {label}
      <select name={name} defaultValue="" required>
        <option value="">Укажите чётность</option>
        <option value="odd">Нечётная</option>
        <option value="even">Чётная</option>
      </select>
    </label>
  )
}

function describe(data: { value: number; sample: number }, unit: string) {
  return data.sample > 0 ? `${data.value} · выборка: ${data.sample} ${unit}` : 'Нет данных'
}
