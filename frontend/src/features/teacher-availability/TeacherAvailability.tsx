import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getJSON, putJSON } from '@/shared/api'

type Status = 'available' | 'preferred' | 'undesired' | 'unavailable'
type Parity = 'every' | 'odd' | 'even'
type Entry = { day: number; period: number; parity: Parity; status: Exclude<Status, 'available'> }
type Dated = { date: string; period: number; source?: string }
type Availability = {
  entries: Entry[]
  dated?: Dated[]
  external_blocks?: { day: number; period: number }[]
}

const statuses: Record<Status, string> = {
  available: 'Доступен',
  preferred: 'Предпочтительно',
  undesired: 'Нежелательно',
  unavailable: 'Недоступен',
}
const days = ['Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Вс']

export function TeacherAvailability() {
  const [open, setOpen] = useState(false)
  return (
    <details onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary>Доступность преподавателей</summary>
      {open && <TeacherList />}
    </details>
  )
}

function TeacherList() {
  const [teacher, setTeacher] = useState('')
  const teachers = useQuery({
    queryKey: ['availability-teachers'],
    queryFn: ({ signal }) => getJSON<{ id: number; full_name: string }[]>('/api/teachers', signal),
  })
  const periods = useQuery({
    queryKey: ['availability-periods'],
    queryFn: ({ signal }) => getJSON<{ number: number }[]>('/api/periods', signal),
  })
  if (teachers.isError || periods.isError)
    return <p role="alert">Не удалось загрузить справочники.</p>
  if (!teachers.data || !periods.data) return <p>Загружаем справочники…</p>
  return (
    <>
      <label>
        Преподаватель{' '}
        <select value={teacher} onChange={(e) => setTeacher(e.target.value)}>
          <option value="">Выберите преподавателя</option>
          {teachers.data.map((t) => (
            <option key={t.id} value={t.id}>
              {t.full_name}
            </option>
          ))}
        </select>
      </label>
      {teacher && (
        <AvailabilityLoader
          key={teacher}
          id={teacher}
          periods={periods.data.map((p) => p.number)}
        />
      )}
    </>
  )
}

function AvailabilityLoader({ id, periods }: { id: string; periods: number[] }) {
  const client = useQueryClient()
  const path = `/api/teachers/${id}/availability`
  const query = useQuery({
    queryKey: ['teacher-availability', id],
    queryFn: ({ signal }) => getJSON<Availability>(path, signal),
  })
  if (query.isError) return <p role="alert">Не удалось загрузить доступность.</p>
  if (!query.data) return <p>Загружаем доступность…</p>
  return (
    <AvailabilityEditor
      path={path}
      initial={query.data}
      periods={periods}
      onSave={(value) => client.setQueryData(['teacher-availability', id], value)}
    />
  )
}

function AvailabilityEditor({
  path,
  initial,
  periods,
  onSave,
}: {
  path: string
  initial: Availability
  periods: number[]
  onSave: (value: Availability) => void
}) {
  const [parity, setParity] = useState<Parity>('every')
  const [entries, setEntries] = useState(initial.entries)
  const [manual, setManual] = useState(
    (initial.dated ?? []).filter((entry) => entry.source === 'manual'),
  )
  const [date, setDate] = useState('')
  const [period, setPeriod] = useState(periods[0] ?? 1)
  const [imported, setImported] = useState(
    (initial.dated ?? []).filter((entry) => entry.source !== 'manual'),
  )
  const mutation = useMutation({
    mutationFn: () => putJSON<Availability>(path, { entries, dated: manual }),
    onSuccess: (result) => {
      onSave(result)
      setEntries(result.entries)
      setManual((result.dated ?? []).filter((entry) => entry.source === 'manual'))
      setImported((result.dated ?? []).filter((entry) => entry.source !== 'manual'))
    },
  })
  function setSlot(day: number, period: number, status: Status) {
    mutation.reset()
    setEntries((previous) => {
      const rest = previous.filter(
        (entry) => !(entry.day === day && entry.period === period && entry.parity === parity),
      )
      return status === 'available' ? rest : [...rest, { day, period, parity, status }]
    })
  }
  return (
    <fieldset disabled={mutation.isPending}>
      <legend>Сетка доступности</legend>
      {!!initial.external_blocks?.length && (
        <p>Запреты из подтверждённых окон внешнего совместителя изменяются в разделе источников.</p>
      )}
      <label>
        Недели{' '}
        <select value={parity} onChange={(event) => setParity(event.target.value as Parity)}>
          <option value="every">Все</option>
          <option value="odd">A</option>
          <option value="even">B</option>
        </select>
      </label>
      <table>
        <thead>
          <tr>
            <th scope="col">Пара</th>
            {days.map((day) => (
              <th scope="col" key={day}>
                {day}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {periods.map((number) => (
            <tr key={number}>
              <th scope="row">{number}</th>
              {days.map((day, index) => (
                <td key={day}>
                  {initial.external_blocks?.some(
                    (entry) => entry.day === index && entry.period === number,
                  ) ? (
                    <span title="Подтверждённое индивидуальное окно">Недоступен</span>
                  ) : (
                    <select
                      aria-label={`${day}, пара ${number}`}
                      value={
                        entries.find(
                          (entry) =>
                            entry.day === index &&
                            entry.period === number &&
                            entry.parity === parity,
                        )?.status ?? 'available'
                      }
                      onChange={(event) => setSlot(index, number, event.target.value as Status)}
                    >
                      {(Object.keys(statuses) as Status[]).map((status) => (
                        <option key={status} value={status}>
                          {statuses[status]}
                        </option>
                      ))}
                    </select>
                  )}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      <h3>Запреты по датам</h3>
      <ul>
        {imported.map((entry) => (
          <li key={`${entry.date}-${entry.period}-${entry.source}`}>
            {entry.date}, пара {entry.period} · Совет ({entry.source?.replace(/^council:/, '')})
          </li>
        ))}
        {manual.map((entry) => (
          <li key={`${entry.date}-${entry.period}`}>
            {entry.date}, пара {entry.period} · Ручной запрет{' '}
            <button
              type="button"
              onClick={() => setManual(manual.filter((item) => item !== entry))}
            >
              Удалить
            </button>
          </li>
        ))}
      </ul>
      <label>
        Дата <input type="date" value={date} onChange={(event) => setDate(event.target.value)} />
      </label>
      <label>
        Пара{' '}
        <select value={period} onChange={(event) => setPeriod(Number(event.target.value))}>
          {periods.map((number) => (
            <option key={number}>{number}</option>
          ))}
        </select>
      </label>
      <button
        type="button"
        disabled={!date || !periods.length}
        onClick={() => {
          if (!manual.some((entry) => entry.date === date && entry.period === period)) {
            setManual([...manual, { date, period }])
          }
        }}
      >
        Добавить запрет
      </button>{' '}
      <button type="button" onClick={() => mutation.mutate()}>
        Сохранить доступность
      </button>
      {mutation.isSuccess && <p role="status">Доступность сохранена.</p>}
      {mutation.isError && <p role="alert">{mutation.error.message}</p>}
    </fieldset>
  )
}
