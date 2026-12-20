import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router'
import { logout, type User } from '@/entities/session'

export function WorkspaceHeader({
  user,
  onLogout,
  generationHref,
  datasetEditorHref,
  savedHref,
  runsHref,
}: {
  user: User
  onLogout: () => void
  generationHref: string
  datasetEditorHref: string
  savedHref: string
  runsHref: string
}) {
  const queryClient = useQueryClient()
  const signOut = useMutation({
    mutationFn: logout,
    onSuccess: () => {
      onLogout()
      void queryClient.invalidateQueries({ queryKey: ['current-user'] })
    },
  })

  return (
    <>
      <div className="workspace-topbar">
        <div>
          <span className="eyebrow">РАБОЧЕЕ МЕСТО</span>
          <h1>Планирование расписания</h1>
        </div>
        <div className="user-menu">
          <span>{user.display_name || user.login}</span>
          <button
            className="quiet-button"
            onClick={() => signOut.mutate()}
            disabled={signOut.isPending}
          >
            Выйти
          </button>
        </div>
      </div>
      {signOut.isError && <p className="error">{signOut.error.message}</p>}

      <nav className="workspace-links" aria-label="Разделы планировщика">
        <Link to={generationHref}>Параметры генерации</Link>
        <Link to={datasetEditorHref}>Редактор данных</Link>
        <Link to={savedHref}>Сохранённые расписания</Link>
        <Link to={runsHref}>{runsHref === '/runs' ? 'Запуски' : 'Запуски сценария'}</Link>
      </nav>
    </>
  )
}
