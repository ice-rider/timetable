import type { PortableDataset } from '@/entities/dataset'
import type { DatasetFormProps, RoomDraft } from '../../model/drafts.ts'

export function RoomForm({
  value: room,
  onChange: setRoom,
  onSubmit: addRoom,
  buildings,
  roomTypes,
}: DatasetFormProps<RoomDraft> & {
  buildings: PortableDataset['buildings']
  roomTypes: PortableDataset['room_types']
}) {
  return (
    <form className="dataset-entry" onSubmit={addRoom}>
      <div className="entry-heading">
        <span className="entry-icon">Б</span>
        <div>
          <h3>Аудитория</h3>
          <p>Тип помещения помогает подбору подходящих комнат.</p>
        </div>
      </div>
      <label>
        Корпус
        <select
          required
          value={room.building}
          onChange={(e) => setRoom({ ...room, building: e.target.value })}
        >
          <option value="">Выберите корпус</option>
          {buildings.map((entry) => (
            <option key={entry.key} value={entry.key}>
              {entry.name}
            </option>
          ))}
        </select>
      </label>
      <label>
        Номер аудитории
        <input
          required
          placeholder="1-101"
          value={room.name}
          onChange={(e) => setRoom({ ...room, name: e.target.value })}
        />
      </label>
      <div className="form-pair">
        <label>
          Тип
          <select value={room.type} onChange={(e) => setRoom({ ...room, type: e.target.value })}>
            {roomTypes.map((entry) => (
              <option key={entry.code} value={entry.code}>
                {entry.name}
              </option>
            ))}
          </select>
        </label>
        <label>
          Вместимость
          <input
            required
            type="number"
            min="1"
            step="1"
            placeholder="Укажите число мест"
            value={room.capacity || ''}
            onChange={(e) => setRoom({ ...room, capacity: Number(e.target.value) })}
          />
        </label>
      </div>
      <label>
        Статус аудитории
        <select
          value={room.source_status ?? 'unknown'}
          onChange={(e) => setRoom({ ...room, source_status: e.target.value })}
        >
          <option value="unknown">Не подтверждён</option>
          <option value="available">Эксплуатируется (подтверждено)</option>
          <option value="repair">На ремонте</option>
          <option value="unavailable">Недоступна</option>
        </select>
      </label>
      <p>Аудитория без подтверждённого статуса эксплуатации не будет предложена для назначения.</p>
      <button className="primary-button" type="submit" disabled={!buildings.length}>
        Добавить аудиторию <span aria-hidden="true">＋</span>
      </button>
    </form>
  )
}
