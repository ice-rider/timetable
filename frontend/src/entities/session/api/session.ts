import { getJSON, postJSON, requestJson } from '@/shared/api'

export interface User {
  id: number
  login: string
  role: 'student' | 'teacher' | 'admin' | 'ai_agent'
  display_name: string
}

export interface Session {
  user: User
  access_token: string
  expires_at: string
}

export function getCurrentUser(signal?: AbortSignal): Promise<User> {
  return getJSON('/api/auth/me', signal)
}

export function login(login: string, password: string): Promise<Session> {
  return postJSON('/api/auth/login', { login, password })
}

export function logout(): Promise<void> {
  return requestJson('/api/auth/logout', { method: 'POST' })
}
