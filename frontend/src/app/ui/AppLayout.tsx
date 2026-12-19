import { Link, NavLink, Outlet, useLocation } from 'react-router'

export function AppLayout() {
  const { pathname } = useLocation()

  return (
    <div className="app">
      <a className="app-skip-link" href="#main-content">
        К содержимому
      </a>
      <header className="app-header">
        <div className="app-header-inner">
          <Link className="app-title" to="/">
            Расписание
          </Link>
          <nav aria-label="Основная навигация">
            <Link
              to="/make-timetable"
              aria-current={
                pathname === '/' ||
                pathname === '/make-timetable' ||
                pathname.startsWith('/make-timetable/')
                  ? 'page'
                  : undefined
              }
            >
              Планирование
            </Link>
            <NavLink to="/runs">Запуски</NavLink>
            <NavLink to="/vizualize-timetable">Визуализация</NavLink>
          </nav>
        </div>
      </header>
      <main className="app-main" id="main-content" tabIndex={-1}>
        <Outlet />
      </main>
    </div>
  )
}
