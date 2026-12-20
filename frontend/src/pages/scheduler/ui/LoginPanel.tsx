import { useMutation } from '@tanstack/react-query'
import { useState } from 'react'
import { login, type User } from '@/entities/session'

export function LoginPanel({ onLogin }: { onLogin: (user: User) => void }) {
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const mutation = useMutation({
    mutationFn: () => login(username, password),
    onSuccess: (session) => onLogin(session.user),
  })

  return (
    <section className="login-page">
      <form
        className="login-card"
        onSubmit={(event) => {
          event.preventDefault()
          mutation.mutate()
        }}
      >
        <div className="eyebrow">TIMETABLE · ПЛАНИРОВАНИЕ</div>
        <h1>Вход в рабочее место</h1>
        <p className="muted">Авторизуйтесь под учётной записью администратора расписания.</p>
        <label>
          Логин
          <input
            autoComplete="username"
            autoFocus
            value={username}
            onChange={(event) => setUsername(event.target.value)}
            required
          />
        </label>
        <label>
          Пароль
          <input
            type="password"
            autoComplete="current-password"
            value={password}
            onChange={(event) => setPassword(event.target.value)}
            required
          />
        </label>
        {mutation.isError && <p className="error">{mutation.error.message}</p>}
        <button className="primary-button full-width" type="submit" disabled={mutation.isPending}>
          {mutation.isPending ? 'Входим…' : 'Войти'}
        </button>
      </form>
    </section>
  )
}
