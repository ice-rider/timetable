import type { UploadError, UploadPhase } from '../model/useTimetableUpload.ts'
import { Dropzone } from './Dropzone.tsx'
import { Loader } from './Loader.tsx'

interface Props {
  phase: Exclude<UploadPhase, { kind: 'ready' }>
  generatedFileMissing: boolean
  onUpload: (files: File[]) => void
  onReset: () => void
}

export function UploadScreen({ phase, generatedFileMissing, onUpload, onReset }: Props) {
  if (phase.kind === 'uploading') {
    return (
      <div className="no-print">
        <Loader done={phase.done} total={phase.total} errors={phase.errors} />
      </div>
    )
  }

  if (phase.kind === 'error') {
    return (
      <div className="upload-screen no-print mx-auto max-w-3xl px-4 py-16">
        <div className="error-panel rounded-lg border border-red-200 bg-red-50 p-6">
          <h2 className="text-lg font-semibold text-red-800">{phase.message}</h2>
          <UploadErrors errors={phase.errors} className="mt-3 space-y-1 text-sm text-red-700" />
          <button
            onClick={onReset}
            className="mt-4 rounded bg-red-600 px-4 py-2 text-sm text-white hover:bg-red-700"
          >
            Попробовать снова
          </button>
        </div>
      </div>
    )
  }

  return generatedFileMissing ? (
    <div className="upload-screen no-print mx-auto max-w-3xl px-4 py-16" role="alert">
      Не найдено расписание для визуализации. Вернитесь к сохранённым вариантам.
    </div>
  ) : (
    <div className="upload-screen no-print mx-auto max-w-3xl px-4 py-16">
      <div className="app-brand mb-5">
        <span className="app-brand-icon">Р</span>
        <span>Расписание</span>
      </div>
      <h1 className="mb-2 text-2xl font-semibold">Визуализация расписания</h1>
      <p className="mb-6 text-sm text-slate-600">
        Загрузите Excel из «Тандема», Excel-файл, экспортированный этим приложением, или файл
        TTX/JSON Lines. Файл обрабатывается на сервере и не сохраняется.
      </p>
      <Dropzone onFiles={onUpload} />
    </div>
  )
}

function UploadErrors({ errors, className }: { errors: UploadError[]; className: string }) {
  return (
    <ul className={className}>
      {errors.map((error, index) => (
        <li key={`${error.file}-${index}`}>
          <span className="font-medium">{error.file}:</span> {error.message}
        </li>
      ))}
    </ul>
  )
}

export function UploadWarning({ errors }: { errors: UploadError[] }) {
  return (
    <div
      role="status"
      className="upload-warning no-print mb-3 rounded border border-amber-200 bg-amber-50 p-3 text-sm text-amber-900"
    >
      Не удалось обработать {errors.length} файл(ов); в расписание вошли успешно обработанные файлы.
      <UploadErrors errors={errors} className="mt-2 space-y-1" />
    </div>
  )
}
