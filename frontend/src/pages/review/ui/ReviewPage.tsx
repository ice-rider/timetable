import { useMutation } from '@tanstack/react-query'
import { uploadReview } from '@/entities/review-report'
import { ReportView } from './ReportView.tsx'

export function ReviewPage() {
  const review = useMutation({ mutationFn: uploadReview })

  return (
    <section className="review">
      <h1>Проверка расписания</h1>
      <p className="muted">
        Загрузите расписание из «Тандема» (.xls / .xlsx) или файл в формате ttx (JSON Lines). Файл
        не сохраняется: система разбирает его и проверяет накладки и качество.
      </p>
      <label className="upload">
        <input
          type="file"
          accept=".xls,.xlsx,.jsonl,.ttx,.json"
          onChange={(e) => {
            const f = e.target.files?.[0]
            if (f) review.mutate(f)
          }}
        />
      </label>
      {review.isPending && <p>Разбор и проверка…</p>}
      {review.isError && <p className="error">Ошибка: {review.error.message}</p>}
      {review.data && <ReportView report={review.data} />}
    </section>
  )
}
