import { useMutation, useQueryClient } from '@tanstack/react-query'
import { logout, type User } from '@/entities/session'

export function WorkspaceHeader({ user, onLogout }: { user: User; onLogout: () => void }) {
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
        <a href="#generation-settings">Параметры генерации</a>
        <a href="#dataset-editor">Редактор данных</a>
        <a href="#saved-schedules">Сохранённые расписания</a>
      </nav>
    </>
  )
}
