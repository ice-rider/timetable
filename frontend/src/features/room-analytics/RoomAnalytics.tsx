import { useMemo, useState } from 'react'
import type { RoomAnalytics as AnalyticsData, RoomUsage } from '@/entities/review-report'

type Props = { analytics: AnalyticsData }
type Dimension = 'building' | 'department' | 'room' | 'week'

const labels: Record<Dimension, string> = {
  building: 'Корпус',
  department: 'Кафедра',
  room: 'Аудитория',
  week: 'Неделя',
}

function options(rows: RoomUsage[], key: Dimension): string[] {
  return [...new Set(rows.map((row) => row[key]))].sort((a, b) => a.localeCompare(b, 'ru'))
}

function exportCSV(rows: RoomUsage[]) {
  const columns = [
    ['building', 'Корпус'],
    ['department', 'Кафедра'],
    ['room', 'Аудитория'],
    ['week', 'Неделя'],
    ['occupied_periods', 'Занято пар'],
    ['available_periods', 'Доступно пар'],
    ['shared', 'Общая площадка'],
    ['physical_room_candidate', 'Кандидат в физический фонд'],
  ] as const
  const quote = (value: unknown) => `"${String(value ?? 'неизвестно').replaceAll('"', '""')}"`
  const csv = [columns.map(([, title]) => quote(title)).join(';')]
  for (const row of rows) csv.push(columns.map(([key]) => quote(row[key])).join(';'))
  const blob = new Blob(['\ufeff', csv.join('\r\n')], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = 'room-analytics.csv'
  link.click()
  URL.revokeObjectURL(url)
}

export function RoomAnalytics({ analytics }: Props) {
  const { rooms: rows, limitations, week_basis: weekBasis } = analytics
  const [filters, setFilters] = useState<Record<Dimension, string>>({
    building: '',
    department: '',
    room: '',
    week: '',
  })
  const filtered = useMemo(
    () =>
      rows.filter((row) =>
        Object.entries(filters).every(([key, value]) => !value || row[key as Dimension] === value),
      ),
    [rows, filters],
  )
  const occupied = filtered.reduce((total, row) => total + row.occupied_periods, 0)
  const available =
    filtered.length > 0 && filtered.every((row) => row.available_periods !== null)
      ? filtered.reduce((total, row) => total + (row.available_periods ?? 0), 0)
      : null

  return (
    <section className="room-analytics">
      <h2>Загрузка аудиторий</h2>
      <p className="muted">
        Занятость считается по фактическим слотам: одинаковый поток в одной комнате учитывается один
        раз. Доступность показана только при наличии подтверждённых данных о фонде.
      </p>
      {weekBasis === 'parity_cycle' && (
        <p className="muted">
          Для этого источника доступны только недели цикла: нечётная и чётная. Полный календарный
          горизонт не задан.
        </p>
      )}
      <div className="controls">
        {(['building', 'department', 'room', 'week'] as const).map((key) => (
          <label key={key}>
            {labels[key]}{' '}
            <select
              value={filters[key]}
              onChange={(event) => setFilters({ ...filters, [key]: event.target.value })}
            >
              <option value="">Все</option>
              {options(rows, key).map((value) => (
                <option key={value} value={value}>
                  {value}
                </option>
              ))}
            </select>
          </label>
        ))}
        <button type="button" onClick={() => exportCSV(filtered)}>
          Экспорт CSV
        </button>
      </div>
      <p>
        Занято: <strong>{occupied}</strong> пар · Доступно:{' '}
        <strong>{available ?? 'неизвестно'}</strong>
      </p>
      <div className="scroll">
        <table className="table">
          <thead>
            <tr>
              <th>Корпус</th>
              <th>Кафедра</th>
              <th>Аудитория</th>
              <th>Неделя</th>
              <th>Занято</th>
              <th>Доступно</th>
              <th>Тип фонда</th>
            </tr>
          </thead>
          <tbody>
            {filtered.map((row) => (
              <tr key={`${row.building}/${row.room}/${row.week}`}>
                <td>{row.building || 'неизвестно'}</td>
                <td>{row.department}</td>
                <td>{row.room}</td>
                <td>{row.week}</td>
                <td>{row.occupied_periods}</td>
                <td>{row.available_periods ?? 'неизвестно'}</td>
                <td>
                  {row.shared
                    ? 'общая площадка'
                    : row.physical_room_candidate
                      ? 'кандидат в физический фонд'
                      : 'вне фонда'}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <h3>Данные, которых не хватает</h3>
      <ul>
        {limitations.map((item) => (
          <li key={item}>{item}</li>
        ))}
      </ul>
      <h3>Дефицит оснащения</h3>
      {analytics.equipment_data_available ? (
        <ul>
          {analytics.equipment_shortages.map((item) => (
            <li key={`${item.building}/${item.room}/${item.week}`}>
              {item.building} · {item.room}: {item.reason}
            </li>
          ))}
        </ul>
      ) : (
        <p className="muted">
          Не рассчитан: нужны полный перечень оборудования комнаты и явные требования занятия для
          каждой физической аудитории.
        </p>
      )}
      <h3>Использование комнат другой кафедры</h3>
      {analytics.department_data_available ? (
        <ul>
          {analytics.other_department_use.map((item) => (
            <li key={`${item.building}/${item.room}/${item.week}`}>
              {item.building} · {item.room}: {item.reason}
            </li>
          ))}
        </ul>
      ) : (
        <p className="muted">
          Не рассчитано: нужны подтверждённые кафедры аудитории и занятия для каждой физической
          аудитории.
        </p>
      )}
    </section>
  )
}
