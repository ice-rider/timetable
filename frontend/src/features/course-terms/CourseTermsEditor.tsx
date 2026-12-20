import { useEffect, useId, useMemo, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError } from '@/shared/api'
import {
  courseTermsKey,
  initialDraft,
  listCourseTerms,
  parseDraft,
  putCourseTerm,
  readDrafts,
  termSignature,
  writeDrafts,
  type CourseTerm,
  type CourseTermItem,
  type TermDraft,
} from './courseTerms'
import './course-terms.css'

const pageSize = 25
const kindNames: Record<string, string> = {
  lecture: 'Лекция',
  seminar: 'Семинар',
  lab: 'Лабораторная',
  practical: 'Практика',
  practice: 'Практика',
}

function termLabel(item: CourseTermItem) {
  const term = item.course_term
  if (!term) return 'Срок не задан'
  return `${term.teaching_weeks} уч. нед. · ${term.confirmed ? 'подтверждён' : 'черновик'}${term.draft_surplus_hours ? ` · +${term.draft_surplus_hours} ак. ч.` : ''}`
}

type Props = {
  ownerID: number
  datasetVersionID: number | null
  visible: boolean
  versionPending: boolean
  versionError?: string
  onRefreshVersion: () => void
}

type Change = {
  datasetVersionID: number
  itemID: number
  revision: number
  term: CourseTerm | null
}

export function CourseTermsEditor({
  ownerID,
  datasetVersionID,
  visible,
  versionPending,
  versionError,
  onRefreshVersion,
}: Props) {
  const client = useQueryClient()
  const [open, setOpen] = useState(false)
  const [controls, setControls] = useState({
    datasetVersionID,
    filter: '',
    page: 0,
    selected: null as number | null,
  })
  const [drafts, setDrafts] = useState(() => readDrafts(ownerID))
  const [draftsStored, setDraftsStored] = useState(true)
  const [message, setMessage] = useState<{
    datasetVersionID: number
    text: string
    error?: boolean
  }>()
  const writeInFlight = useRef(false)
  const editorForm = useRef<HTMLFormElement>(null)
  const filterID = useId()
  const descriptionID = useId()
  const settings =
    controls.datasetVersionID === datasetVersionID
      ? controls
      : { datasetVersionID, filter: '', page: 0, selected: null }
  const query = useQuery({
    queryKey: courseTermsKey(datasetVersionID),
    queryFn: ({ signal }) => listCourseTerms(datasetVersionID!, signal),
    enabled: visible && open && datasetVersionID !== null && !versionPending && !versionError,
    retry: false,
  })
  const snapshot = query.data?.dataset_version_id === datasetVersionID ? query.data : undefined
  const items = snapshot?.items
  const filter = settings.filter.trim().toLocaleLowerCase('ru')
  const filtered = useMemo(
    () =>
      (items ?? []).filter(
        (item) =>
          !filter ||
          `${item.item_id} ${item.discipline} ${kindNames[item.kind] ?? item.kind}`
            .toLocaleLowerCase('ru')
            .includes(filter),
      ),
    [items, filter],
  )
  const lastPage = Math.max(0, Math.ceil(filtered.length / pageSize) - 1)
  const page = Math.min(settings.page, lastPage)
  const selected = items?.find((item) => item.item_id === settings.selected)
  const semesterWeeks = snapshot?.semester_weeks || 52
  const allowsSurplus = selected?.kind !== 'lab'
  const draftKey =
    datasetVersionID !== null && selected ? `${datasetVersionID}:${selected.item_id}` : undefined
  const storedDraft = draftKey ? drafts[draftKey] : undefined
  const draft = selected
    ? (storedDraft ?? initialDraft(selected.course_term, semesterWeeks))
    : undefined
  const parsed = draft ? parseDraft(draft, semesterWeeks, allowsSurplus) : null
  const changedOnServer = Boolean(
    storedDraft && selected && storedDraft.base !== termSignature(selected.course_term),
  )
  const staleDataset = query.error instanceof ApiError && query.error.code === 'dataset_changed'

  function updateDrafts(updater: (value: typeof drafts) => typeof drafts) {
    setDrafts(updater)
  }

  useEffect(() => {
    // Persist immediately; report the external storage result after the effect.
    const stored = writeDrafts(ownerID, drafts)
    let current = true
    queueMicrotask(() => {
      if (current) setDraftsStored(stored)
    })
    return () => {
      current = false
    }
  }, [ownerID, drafts])

  useEffect(() => {
    if (!settings.selected || !open || !visible) return
    editorForm.current?.focus()
  }, [open, visible, settings.selected])

  const save = useMutation({
    mutationFn: ({ datasetVersionID: version, itemID, revision, term }: Change) =>
      putCourseTerm(version, itemID, revision, term),
    onSuccess: (updated, change) => {
      if (updated.dataset_version_id !== change.datasetVersionID) {
        setMessage({
          datasetVersionID: change.datasetVersionID,
          error: true,
          text: 'Сервер вернул другую версию набора. Перезагрузите сведения, не повторяя запись вслепую.',
        })
        return
      }
      client.setQueryData(courseTermsKey(change.datasetVersionID), updated)
      updateDrafts((existing) => {
        const next = { ...existing }
        delete next[`${change.datasetVersionID}:${change.itemID}`]
        return next
      })
      setMessage({
        datasetVersionID: change.datasetVersionID,
        text: change.term
          ? 'Срок курса сохранён для новых сценариев.'
          : 'Ручная настройка снята для новых сценариев.',
      })
    },
    onError: (error, change) => {
      const sameRevision = error instanceof ApiError && error.code === 'course_terms_stale'
      const otherDataset = error instanceof ApiError && error.code === 'dataset_changed'
      setMessage({
        datasetVersionID: change.datasetVersionID,
        error: true,
        text: sameRevision
          ? 'Сроки изменились в другой вкладке. Загружаем новую версию; ваши поля сохранены.'
          : otherDataset
            ? 'Активный набор сменился. Изменения не перенесены в другой набор.'
            : `Не удалось сохранить срок: ${error.message}`,
      })
      if (sameRevision)
        void client.invalidateQueries({ queryKey: courseTermsKey(change.datasetVersionID) })
      if (otherDataset) onRefreshVersion()
    },
    onSettled: () => {
      writeInFlight.current = false
    },
  })
  const canWrite = Boolean(
    open &&
    visible &&
    snapshot &&
    !versionPending &&
    !versionError &&
    !query.isError &&
    !query.isFetching &&
    !save.isPending &&
    selected?.editable,
  )
  const status = message?.datasetVersionID === datasetVersionID ? message : undefined

  function assignField<K extends 'start' | 'weeks' | 'confirmed' | 'surplus'>(
    key: K,
    value: TermDraft[K],
  ) {
    if (!selected || !draftKey || !draft || save.isPending) return
    updateDrafts((existing) => ({
      ...existing,
      [draftKey]: { ...(existing[draftKey] ?? draft), [key]: value },
    }))
    setMessage(undefined)
  }

  function discardDraft() {
    if (!draftKey) return
    updateDrafts((existing) => {
      const next = { ...existing }
      delete next[draftKey]
      return next
    })
    setMessage(undefined)
  }

  function write(term: CourseTerm | null) {
    if (!canWrite || !snapshot || !selected || changedOnServer || writeInFlight.current) return
    if (
      !term &&
      (!selected.course_term ||
        !window.confirm(
          `Снять ручную настройку для «${selected.discipline}»? Она исчезнет только из новых сценариев.`,
        ))
    )
      return
    writeInFlight.current = true
    setMessage(undefined)
    save.mutate({
      datasetVersionID: snapshot.dataset_version_id,
      itemID: selected.item_id,
      revision: snapshot.revision,
      term,
    })
  }

  return (
    <details
      className="panel course-terms"
      id="course-terms"
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary>Сроки курсов</summary>
      {open && (
        <div className="course-terms-body">
          <p>
            Эти настройки применяются только к новым сценариям активного набора. Текущие расчёты и
            сохранённые версии не изменятся.
          </p>
          <p>
            У отдельных курсов без подтверждённого срока решатель использует рабочую гипотезу в 12
            учебных недель. Срок курса не заменяет календарь групп.
          </p>
          {datasetVersionID !== null && (
            <p className="muted">
              Активный набор №{datasetVersionID}
              {snapshot ? ` · ревизия сроков ${snapshot.revision}` : ''}
            </p>
          )}
          {(versionPending || (datasetVersionID !== null && query.isPending && !versionError)) && (
            <p role="status">Проверяем активный набор и сроки…</p>
          )}
          {versionError && (
            <p className="error" role="alert">
              Не удалось проверить активный набор: {versionError}
            </p>
          )}
          {!versionPending && !versionError && datasetVersionID === null && (
            <p>Сначала загрузите активный учебный набор на шаге «Загрузка».</p>
          )}
          {query.isError && !versionError && (
            <p className="error" role="alert">
              Не удалось загрузить сроки курсов: {query.error.message}
            </p>
          )}
          {(versionError || staleDataset) && (
            <button
              className="quiet-button"
              type="button"
              disabled={versionPending}
              onClick={onRefreshVersion}
            >
              Проверить активную версию
            </button>
          )}
          {query.isError && !staleDataset && !versionError && (
            <button
              className="quiet-button"
              type="button"
              disabled={query.isFetching}
              onClick={() => void query.refetch()}
            >
              Повторить загрузку сроков
            </button>
          )}
          {query.data && !snapshot && (
            <p className="error" role="alert">
              Сервер вернул сроки другого набора. Запись отключена.
            </p>
          )}
          {!draftsStored && (
            <p className="warning" role="status">
              Хранилище вкладки недоступно: несохранённые поля будут потеряны после её обновления.
            </p>
          )}
          {status && (
            <p
              className={status.error ? 'error' : 'success-message'}
              role={status.error ? 'alert' : 'status'}
            >
              {status.text}
            </p>
          )}
          {snapshot && (
            <>
              <label htmlFor={filterID}>Поиск позиции нагрузки</label>
              <input
                id={filterID}
                type="search"
                value={settings.filter}
                placeholder="Дисциплина, вид занятия или номер позиции"
                onChange={(event) =>
                  setControls({ ...settings, filter: event.target.value, page: 0 })
                }
              />
              <p role="status">Найдено позиций: {filtered.length}.</p>
              {filtered.length > 0 && (
                <ul className="course-term-list" aria-label="Позиции учебной нагрузки">
                  {filtered.slice(page * pageSize, (page + 1) * pageSize).map((item) => (
                    <li key={item.item_id}>
                      <button
                        className="quiet-button"
                        type="button"
                        aria-pressed={settings.selected === item.item_id}
                        onClick={() => {
                          if (settings.selected === item.item_id) editorForm.current?.focus()
                          else setControls({ ...settings, selected: item.item_id })
                        }}
                      >
                        {item.discipline} · {kindNames[item.kind] ?? item.kind} · №{item.item_id}
                      </button>
                      <span>
                        {item.required_hours} ак. ч. · {termLabel(item)}
                        {!item.editable ? ' · только просмотр' : ''}
                        {drafts[`${snapshot.dataset_version_id}:${item.item_id}`]
                          ? ' · есть несохранённые поля'
                          : ''}
                      </span>
                    </li>
                  ))}
                </ul>
              )}
              {lastPage > 0 && (
                <nav aria-label="Страницы позиций курса" className="course-term-pages">
                  <button
                    type="button"
                    className="quiet-button"
                    disabled={!page}
                    onClick={() => setControls({ ...settings, page: page - 1 })}
                  >
                    Предыдущая
                  </button>
                  <span>
                    Страница {page + 1} из {lastPage + 1}
                  </span>
                  <button
                    type="button"
                    className="quiet-button"
                    disabled={page === lastPage}
                    onClick={() => setControls({ ...settings, page: page + 1 })}
                  >
                    Следующая
                  </button>
                </nav>
              )}
              {selected && draft && (
                <form
                  className="course-term-form"
                  ref={editorForm}
                  tabIndex={-1}
                  aria-labelledby={descriptionID}
                  onSubmit={(event) => {
                    event.preventDefault()
                    if (parsed) write(parsed)
                  }}
                >
                  <h3 id={descriptionID}>
                    {selected.discipline} · настройка позиции №{selected.item_id}
                  </h3>
                  {!selected.editable ? (
                    <p>{selected.reason || 'Для этой позиции отдельный срок не редактируется.'}</p>
                  ) : (
                    <>
                      <fieldset
                        disabled={
                          save.isPending || versionPending || Boolean(versionError) || query.isError
                        }
                      >
                        <legend>Учебные недели</legend>
                        <label>
                          Начальная неделя (0 или пусто — первая общая)
                          <input
                            type="number"
                            min="0"
                            max={semesterWeeks}
                            step="1"
                            value={draft.start}
                            onChange={(event) => assignField('start', event.target.value)}
                          />
                        </label>
                        <label>
                          Число учебных недель
                          <input
                            type="number"
                            required
                            min="1"
                            max={semesterWeeks}
                            step="1"
                            value={draft.weeks}
                            onChange={(event) => assignField('weeks', event.target.value)}
                          />
                        </label>
                        {allowsSurplus ? (
                          <label>
                            Дополнительные академические часы в черновике
                            <input
                              type="number"
                              required
                              min="0"
                              max="104"
                              step="2"
                              value={draft.surplus}
                              onChange={(event) => assignField('surplus', event.target.value)}
                            />
                            {selected.draft_reserve_occurrences !== undefined && (
                              <span className="muted">
                                Дополнительных записей в активном наборе:{' '}
                                {selected.draft_reserve_occurrences}. Это резерв, не гарантия
                                размещения.
                              </span>
                            )}
                          </label>
                        ) : (
                          <p className="muted">
                            Для лабораторных занятий можно менять срок, но не запрашивать
                            дополнительные часы.
                          </p>
                        )}
                        <label className="course-term-check">
                          <input
                            type="checkbox"
                            checked={draft.confirmed}
                            onChange={(event) => assignField('confirmed', event.target.checked)}
                          />{' '}
                          Срок подтверждён
                        </label>
                      </fieldset>
                      {!parsed && (
                        <p className="error" role="alert">
                          Проверьте, что курс укладывается в {semesterWeeks} учебных недель
                          {allowsSurplus ? ', а дополнительные часы чётные и не больше 104' : ''}.
                        </p>
                      )}
                      {changedOnServer && (
                        <div className="warning" role="status">
                          <p>
                            Сохранённый срок этой позиции изменился: {termLabel(selected)}. Сравните
                            с вашими полями. Они не будут отправлены, пока вы не сравните версии.
                          </p>
                          <button
                            type="button"
                            className="quiet-button"
                            disabled={save.isPending}
                            onClick={() => {
                              if (!draftKey) return
                              updateDrafts((existing) => ({
                                ...existing,
                                [draftKey]: { ...draft, base: termSignature(selected.course_term) },
                              }))
                            }}
                          >
                            Сравнил: оставить мои поля
                          </button>
                        </div>
                      )}
                      <div className="course-term-actions">
                        <button
                          type="submit"
                          className="primary-button"
                          disabled={!canWrite || !parsed || !storedDraft || changedOnServer}
                        >
                          {save.isPending ? 'Сохраняем…' : 'Сохранить срок'}
                        </button>
                        {storedDraft && (
                          <button
                            type="button"
                            className="quiet-button"
                            disabled={save.isPending}
                            onClick={discardDraft}
                          >
                            Отменить правки
                          </button>
                        )}
                        {selected.course_term && (
                          <button
                            type="button"
                            className="quiet-button"
                            disabled={!canWrite || changedOnServer || Boolean(storedDraft)}
                            onClick={() => write(null)}
                          >
                            Снять ручную настройку
                          </button>
                        )}
                      </div>
                    </>
                  )}
                </form>
              )}
            </>
          )}
        </div>
      )}
    </details>
  )
}
