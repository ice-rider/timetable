import { useEffect, useId, useRef, useState } from 'react'
import { classifySource, type Classification, type ImportSource } from './classifySources'
import {
  readSourceDraft,
  saveSourceDraft,
  sourceFingerprint,
  type RememberedSource,
} from './sourceDraft'
import './bulk-source-upload.css'

type SourceLabel = { id: ImportSource; title: string }
type QueueEntry = {
  id: number
  file: File
  phase: 'reading' | 'ready' | 'duplicate'
  classification?: Classification
  choice?: ImportSource
  assigned?: ImportSource
  fingerprint?: string
}

export function BulkSourceUpload({
  sources,
  currentFiles,
  sourceMessages,
  appliedSources,
  disabled,
  onAssign,
}: {
  sources: SourceLabel[]
  currentFiles: Partial<Record<ImportSource, File>>
  sourceMessages: Partial<Record<ImportSource, string>>
  appliedSources: Partial<Record<ImportSource, { file: File; version: number }>>
  disabled: boolean
  onAssign: (source: ImportSource, file: File, appliedVersion?: number) => void
}) {
  const [queue, setQueue] = useState<QueueEntry[]>([])
  const [dragging, setDragging] = useState(false)
  const [remembered, setRemembered] = useState(readSourceDraft)
  const [storageFailed, setStorageFailed] = useState(false)
  const rememberedRef = useRef(remembered)

  function updateRemembered(records: RememberedSource[]) {
    rememberedRef.current = records
    setRemembered(records)
    setStorageFailed(!saveSourceDraft(records))
  }

  useEffect(() => {
    const current = rememberedRef.current
    const updated = current.map((entry) => {
      const applied = appliedSources[entry.source]
      if (
        !applied ||
        !queue.some(
          (item) =>
            item.file === applied.file &&
            item.assigned === entry.source &&
            item.fingerprint === entry.fingerprint,
        )
      )
        return entry
      return entry.appliedVersion === applied.version
        ? entry
        : { ...entry, appliedVersion: applied.version }
    })
    if (updated.some((entry, index) => entry !== current[index])) updateRemembered(updated)
  }, [appliedSources, queue])
  const seenFiles = useRef<File[]>([])
  const sequence = useRef(0)
  const pending = useRef(Promise.resolve())
  const title = useId()
  const help = useId()
  const sourceTitle = (source: ImportSource) =>
    sources.find((item) => item.id === source)?.title ?? source
  const patch = (id: number, entry: Partial<QueueEntry>) =>
    setQueue((items) => items.map((item) => (item.id === id ? { ...item, ...entry } : item)))

  function enqueue(files: File[]) {
    if (!files.length) return
    const entries = files.map((file): QueueEntry => ({
      id: sequence.current++,
      file,
      phase: 'reading',
    }))
    setQueue((current) => [...current, ...entries])
    for (const { id, file } of entries) {
      pending.current = pending.current.then(async () => {
        try {
          const classification = await classifySource(file)
          if (!classification.error) {
            // Compare exact contents, not filenames, even on a plain-HTTP local network.
            const sameSize = seenFiles.current.filter((item) => item.size === file.size)
            if (sameSize.length > 0) {
              const bytes = new Uint8Array(await file.arrayBuffer())
              for (const previous of sameSize) {
                const priorBytes = new Uint8Array(await previous.arrayBuffer())
                if (bytes.every((byte, index) => byte === priorBytes[index])) {
                  patch(id, { phase: 'duplicate' })
                  return
                }
              }
            }
            seenFiles.current.push(file)
          }
          const fingerprint = !classification.error ? await sourceFingerprint(file) : undefined
          const match =
            fingerprint &&
            rememberedRef.current.find(
              (entry) =>
                entry.fingerprint === fingerprint && classification.options.includes(entry.source),
            )
          patch(id, {
            phase: 'ready',
            classification,
            fingerprint,
            choice: match
              ? match.source
              : classification.matches.length === 1
                ? classification.matches[0]
                : undefined,
          })
        } catch {
          patch(id, {
            phase: 'ready',
            classification: {
              options: [],
              matches: [],
              error: 'Ошибка чтения файла. Выберите его повторно.',
            },
          })
        }
      })
    }
  }

  const toReattach = remembered.filter(
    (entry) =>
      !queue.some(
        (item) =>
          item.assigned === entry.source &&
          currentFiles[entry.source] === item.file &&
          item.fingerprint === entry.fingerprint,
      ),
  )
  const missing = sources.filter(({ id }) => id !== 'history' && !currentFiles[id])
  return (
    <section className="bulk-source-upload" aria-labelledby={title}>
      <h3 id={title}>Загрузить источники вместе</h3>
      <label
        className={`bulk-source-drop${dragging ? ' bulk-source-drop-active' : ''}`}
        onDragOver={(event) => {
          event.preventDefault()
          setDragging(true)
        }}
        onDragLeave={() => setDragging(false)}
        onDrop={(event) => {
          event.preventDefault()
          setDragging(false)
          if (!disabled) enqueue(Array.from(event.dataTransfer.files))
        }}
      >
        <strong>Перетащите файлы сюда или выберите несколько</strong>
        <input
          aria-label="Выбрать файлы источников"
          aria-describedby={help}
          type="file"
          multiple
          accept=".xlsx,.xlsm,.json"
          disabled={disabled}
          onChange={(event) => {
            enqueue(Array.from(event.currentTarget.files ?? []))
            event.currentTarget.value = ''
          }}
        />
      </label>
      <p id={help}>
        XLSX, XLSM, JSON. Подтвердите назначение каждого файла, затем проверьте его в карточке
        источника. Загрузка сама по себе не меняет активный набор. После обновления страницы файл
        нужно выбрать снова: вкладка запоминает назначение по отпечатку, без имени и содержимого.
      </p>
      {storageFailed && (
        <p role="status">
          Восстановление назначений недоступно для этой вкладки. Можно продолжить, но после
          обновления назначения придётся указать заново.
        </p>
      )}
      {remembered.length > 0 && (
        <div>
          {toReattach.length > 0 && (
            <p role="status">
              Чтобы продолжить, повторно выберите файлы:{' '}
              {toReattach
                .map(
                  ({ source, appliedVersion }) =>
                    `${sourceTitle(source)}${appliedVersion ? ` (ранее активирована версия ${appliedVersion})` : ''}`,
                )
                .join(', ')}
              .
            </p>
          )}
          <button type="button" onClick={() => updateRemembered([])}>
            Забыть сохранённые назначения
          </button>
        </div>
      )}
      {queue.length > 0 && (
        <ul aria-label="Очередь файлов источников" className="bulk-source-queue">
          {queue.map((entry) => {
            const { id, file, phase, classification, choice, assigned, fingerprint } = entry
            const restored =
              fingerprint &&
              remembered.find(
                (record) => record.source === choice && record.fingerprint === fingerprint,
              )
            const attached = assigned !== undefined && currentFiles[assigned] === file
            const replaces =
              choice !== undefined &&
              currentFiles[choice] !== undefined &&
              currentFiles[choice] !== file
            return (
              <li key={id}>
                <strong>{file.name}</strong>
                <span role="status">
                  {attached
                    ? `Назначен: ${sourceTitle(assigned)}. ${sourceMessages[assigned] || 'Продолжите проверку в карточке.'}`
                    : phase === 'reading'
                      ? 'Проверяем формат…'
                      : phase === 'duplicate'
                        ? 'Повтор: этот файл уже в очереди.'
                        : restored
                          ? `Сохранённое назначение: ${sourceTitle(restored.source)}. Подтвердите повторную привязку.`
                          : (classification?.error ??
                            (classification?.matches.length === 1
                              ? `Распознан: ${sourceTitle(classification.matches[0]!)}.`
                              : classification?.matches.length
                                ? `Неоднозначно: ${classification.matches.map(sourceTitle).join(', ')}.`
                                : 'Назначение не распознано. Выберите источник вручную.'))}
                </span>
                {attached ? (
                  <a href={`#source-${assigned}`}>Перейти к проверке</a>
                ) : (
                  classification &&
                  classification.options.length > 0 && (
                    <>
                      <label>
                        Источник{' '}
                        <select
                          aria-label={`Источник файла ${file.name} (${id + 1})`}
                          value={choice ?? ''}
                          disabled={disabled}
                          onChange={(event) => {
                            const source = classification.options.find(
                              (item) => item === event.target.value,
                            )
                            patch(id, { choice: source })
                          }}
                        >
                          <option value="">Выберите источник…</option>
                          {classification.options.map((source) => (
                            <option key={source} value={source}>
                              {sourceTitle(source)}
                            </option>
                          ))}
                        </select>
                      </label>
                      <button
                        type="button"
                        disabled={!choice || disabled}
                        onClick={() => {
                          if (!choice) return
                          onAssign(choice, file, restored ? restored.appliedVersion : undefined)
                          patch(id, { assigned: choice })
                          if (fingerprint)
                            updateRemembered([
                              ...rememberedRef.current.filter(
                                (record) =>
                                  record.source !== choice && record.fingerprint !== fingerprint,
                              ),
                              {
                                source: choice,
                                fingerprint,
                                appliedVersion: restored ? restored.appliedVersion : undefined,
                              },
                            ])
                          else setStorageFailed(true)
                        }}
                      >
                        {replaces ? 'Заменить файл в карточке' : 'Назначить файл'}
                      </button>
                    </>
                  )
                )}
              </li>
            )
          })}
        </ul>
      )}
      {missing.length > 0 && (
        <p>Файлы ещё не выбраны: {missing.map(({ title: source }) => source).join(', ')}.</p>
      )}
    </section>
  )
}
