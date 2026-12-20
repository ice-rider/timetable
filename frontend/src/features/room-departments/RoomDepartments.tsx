import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { listDepartments } from '@/entities/dataset'
import { getJSON, putJSON } from '@/shared/api'

interface RoomDepartment {
  id: number
  building: string
  name: string
  floor: string
  status: string
  equipment: string[]
  source: string
  suggested_department: string
  suggestion_status: 'unresolved' | 'resolved' | 'ambiguous'
  confirmed: boolean
  department_keys: string[]
  shared: boolean
  source_changed: boolean
}

type Filters = { building: string; floor: string; equipment: string; status: string }
const emptyFilters: Filters = { building: '', floor: '', equipment: '', status: '' }
const filterLabels: Record<keyof Filters, string> = {
  building: 'Корпус',
  floor: 'Этаж',
  equipment: 'Оснащение',
  status: 'Статус',
}

export function RoomDepartments() {
  const [open, setOpen] = useState(false)
  return (
    <details onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary>Кафедры кабинетов</summary>
      {open && <RoomDepartmentEditor />}
    </details>
  )
}

function RoomDepartmentEditor() {
  const client = useQueryClient()
  const roomsQuery = useQuery({
    queryKey: ['room-departments'],
    queryFn: ({ signal }) => getJSON<RoomDepartment[]>('/api/room-departments', signal),
  })
  const departmentsQuery = useQuery({
    queryKey: ['departments'],
    queryFn: ({ signal }) => listDepartments(signal),
  })
  const [filters, setFilters] = useState(emptyFilters)
  const [selected, setSelected] = useState<number[]>([])
  const [keys, setKeys] = useState<string[]>([])
  const [shared, setShared] = useState(false)
  const [message, setMessage] = useState('')
  const rooms = roomsQuery.data ?? []
  const departments = departmentsQuery.data ?? []
  const departmentNames = new Map(departments.map(({ key, name }) => [key, name]))
  const visible = rooms.filter(
    (room) =>
      (!filters.building || room.building === filters.building) &&
      (!filters.floor || room.floor === filters.floor) &&
      (!filters.status || room.status === filters.status) &&
      (!filters.equipment || room.equipment.includes(filters.equipment)),
  )
  const options = {
    building: rooms.map((room) => room.building),
    floor: rooms.map((room) => room.floor),
    status: rooms.map((room) => room.status),
    equipment: rooms.flatMap((room) => room.equipment),
  }
  const save = useMutation({
    mutationFn: (clear: boolean) =>
      putJSON('/api/room-departments', {
        room_ids: selected,
        department_keys: clear ? [] : keys,
        shared: !clear && shared,
        clear,
      }),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ['room-departments'] })
      reset()
      setMessage('Изменения сохранены.')
    },
  })

  function reset() {
    setSelected([])
    setKeys([])
    setShared(false)
    setMessage('')
    save.reset()
  }

  function toggleRoom(room: RoomDepartment) {
    setMessage('')
    if (selected.includes(room.id)) {
      setSelected(selected.filter((id) => id !== room.id))
      return
    }
    if (!selected.length) {
      setKeys(
        room.confirmed
          ? room.department_keys
          : room.suggested_department
            ? [room.suggested_department]
            : [],
      )
      setShared(room.shared)
    }
    setSelected([...selected, room.id])
  }

  if (roomsQuery.isPending || departmentsQuery.isPending) return <p>Загружаем кабинеты…</p>
  if (roomsQuery.isError || departmentsQuery.isError)
    return <p role="alert">Не удалось загрузить справочник.</p>
  return (
    <section aria-label="Кафедры кабинетов">
      <fieldset>
        <legend>Фильтры кабинетов</legend>
        {(Object.keys(filterLabels) as (keyof Filters)[]).map((filter) => (
          <label key={filter}>
            {filterLabels[filter]}
            <select
              value={filters[filter]}
              onChange={(event) => {
                setFilters({ ...filters, [filter]: event.target.value })
              }}
            >
              <option value="">Все</option>
              {[...new Set(options[filter].filter(Boolean))].sort().map((value) => (
                <option key={value} value={value}>
                  {value}
                </option>
              ))}
            </select>
          </label>
        ))}
      </fieldset>
      <table>
        <thead>
          <tr>
            <th scope="col">Кабинет</th>
            <th scope="col">Источник</th>
            <th scope="col">Назначение</th>
          </tr>
        </thead>
        <tbody>
          {visible.map((room) => (
            <tr key={room.id}>
              <td>
                <label>
                  <input
                    type="checkbox"
                    checked={selected.includes(room.id)}
                    disabled={save.isPending}
                    onChange={() => toggleRoom(room)}
                  />
                  {room.building} / {room.name}
                </label>
              </td>
              <td>
                {room.source || '—'}
                {room.source_changed && <p>Значение изменилось после подтверждения.</p>}
              </td>
              <td>
                {room.confirmed
                  ? [
                      ...room.department_keys.map((key) => departmentNames.get(key) ?? key),
                      ...(room.shared ? ['Общий фонд'] : []),
                    ].join(', ') || 'Без кафедры'
                  : room.suggested_department
                    ? `Подсказка: ${departmentNames.get(room.suggested_department)}`
                    : room.suggestion_status === 'ambiguous'
                      ? 'Неоднозначно'
                      : 'Требуется сверка'}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {!visible.length && <p>Кабинеты не найдены.</p>}
      <fieldset disabled={!selected.length || save.isPending}>
        <legend>Назначение для выбранных кабинетов ({selected.length})</legend>
        {departments.map(({ key, name }) => (
          <label key={key}>
            <input
              type="checkbox"
              checked={keys.includes(key)}
              onChange={() => {
                setKeys(
                  keys.includes(key) ? keys.filter((current) => current !== key) : [...keys, key],
                )
              }}
            />
            {name}
          </label>
        ))}
        <label>
          <input
            type="checkbox"
            checked={shared}
            onChange={(event) => setShared(event.target.checked)}
          />
          Общий фонд
        </label>
        <button type="button" onClick={() => save.mutate(false)}>
          Подтвердить
        </button>
        <button type="button" onClick={() => save.mutate(true)}>
          Снять подтверждение
        </button>
        <button type="button" onClick={reset}>
          Отменить изменения
        </button>
      </fieldset>
      {message && <p role="status">{message}</p>}
      {save.isError && <p role="alert">{save.error.message}</p>}
    </section>
  )
}
