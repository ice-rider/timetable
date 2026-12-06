import { useRef } from 'react'

export function DatasetEditorHeader({
  loadFile,
  downloadFile,
}: {
  loadFile: (file?: File) => Promise<void>
  downloadFile: () => void
}) {
  const fileInput = useRef<HTMLInputElement>(null)
  return (
    <header className="dataset-editor-header">
      <div>
        <span className="eyebrow">ИСХОДНЫЕ ДАННЫЕ</span>
        <h2 id="dataset-editor-title">Подготовка расписания</h2>
        <p>Заполните справочники и распределите часы по дисциплинам.</p>
      </div>
      <div className="dataset-editor-actions">
        <button className="quiet-button" onClick={() => fileInput.current?.click()}>
          <span aria-hidden="true">↥</span> Загрузить JSON
        </button>
        <button className="quiet-button" onClick={downloadFile}>
          Скачать JSON <span aria-hidden="true">↧</span>
        </button>
        <input
          ref={fileInput}
          className="visually-hidden"
          type="file"
          accept=".json,application/json"
          aria-label="Выбрать JSON-дамп"
          onChange={(event) => {
            void loadFile(event.target.files?.[0])
            event.currentTarget.value = ''
          }}
        />
      </div>
    </header>
  )
}
