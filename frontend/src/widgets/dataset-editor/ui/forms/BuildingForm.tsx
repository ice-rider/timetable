import type { DatasetFormProps, BuildingDraft } from '../../model/drafts.ts'

export function BuildingForm({
  value: building,
  onChange: setBuilding,
  onSubmit: addBuilding,
}: DatasetFormProps<BuildingDraft>) {
  return (
    <form className="dataset-entry" onSubmit={addBuilding}>
      <div className="entry-heading">
        <span className="entry-icon">А</span>
        <div>
          <h3>Корпус</h3>
          <p>Сначала добавьте корпус, чтобы привязать аудитории.</p>
        </div>
      </div>
      <label>
        Название корпуса
        <input
          required
          placeholder="Корпус 1"
          value={building.name}
          onChange={(e) => setBuilding({ ...building, name: e.target.value })}
        />
      </label>
      <label>
        Адрес <span className="optional">необязательно</span>
        <input
          placeholder="Улица, дом"
          value={building.address}
          onChange={(e) => setBuilding({ ...building, address: e.target.value })}
        />
      </label>
      <button className="quiet-button" type="submit">
        Добавить корпус
      </button>
    </form>
  )
}
