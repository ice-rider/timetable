import { useQuery, useQueryClient } from '@tanstack/react-query'
import { getCurrentUser } from '@/entities/session'
import { ApiError } from '@/shared/api'
import { LoginPanel } from './LoginPanel.tsx'
import { Workspace } from './Workspace.tsx'

export function SchedulerPage() {
  const queryClient = useQueryClient()
  const account = useQuery({
    queryKey: ['current-user'],
    queryFn: ({ signal }) => getCurrentUser(signal),
    retry: false,
  })

  if (account.isPending) return <div className="page-loading">Проверяем сессию…</div>
  if (account.isError && account.error instanceof ApiError && account.error.status === 401)
    return <LoginPanel onLogin={(user) => queryClient.setQueryData(['current-user'], user)} />
  if (account.isError)
    return <PageError title="Не удалось подключиться" message={account.error.message} />
  if (account.data.role !== 'admin')
    return (
      <PageError
        title="Нужен доступ администратора"
        message={`Текущая учётная запись имеет роль «${account.data.role}».`}
      />
    )

  return <Workspace user={account.data} onLogout={() => queryClient.clear()} />
}

function PageError({ title, message }: { title: string; message: string }) {
  return (
    <section className="page-error">
      <h1>{title}</h1>
      <p>{message}</p>
    </section>
  )
}
