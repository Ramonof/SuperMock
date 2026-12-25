import { useColorMode } from '@chakra-ui/react'
import { createRootRouteWithContext, Link, Outlet, useLocation, useNavigate } from '@tanstack/react-router'
import { IoMoon } from 'react-icons/io5'
import { LuSun, LuUserRound } from 'react-icons/lu'

import OperationBrowser from '@/components/generic/OperationBrowser'
import { ShortcutButton, ShortcutProvider } from '@/components/generic/Shortcuts'
import type { AuthState } from '@/context/auth'

interface MyRouterContext {
  auth: AuthState
}

function RootLayout() {
  const { auth } = Route.useRouteContext()
  const { colorMode, toggleColorMode } = useColorMode()
  const location = useLocation()
  const navigate = useNavigate()

  function redirectOnClick(): void {
    navigate({ to: '/login', search: { redirect: location.href } })
  }

  return (
    <ShortcutProvider><div className="app-shell">
      <header className="site-header">
        <nav className="site-header__inner" aria-label="Main navigation">
          <Link to="/" className="brand" aria-label="SuperMock home">
            <span className="brand-mark">SM</span>
            <span>SuperMock</span>
          </Link>
          <div className="site-nav">
            <Link to="/about" activeProps={{ className: 'active' }}>About</Link>
            <Link to="/projects" activeProps={{ className: 'active' }}>Projects</Link>
          </div>
          <div className="site-actions">
            {auth.isAuthenticated && <OperationBrowser project={location.pathname.match(/^\/project\/(\d+)/)?.[1]} />}
            {auth.isAuthenticated && <ShortcutButton
              projects={() => navigate({ to: '/projects' })}
              sources={() => navigate({ to: '/projects', hash: 'data-sources' })}
            />}
            {auth.isAuthenticated && <Link to="/dashboard" className="profile-link" aria-label="My profile">
              <LuUserRound aria-hidden="true" /><span className="site-user">{auth.user?.user}</span>
            </Link>}
            <button
              className="theme-toggle"
              type="button"
              onClick={toggleColorMode}
              aria-label={`Switch to ${colorMode === 'light' ? 'dark' : 'light'} theme`}
            >
              {colorMode === 'light' ? <IoMoon /> : <LuSun size={18} />}
            </button>
            {auth.isAuthenticated
              ? <button type="button" onClick={auth.logout}>Sign Out</button>
              : <button type="button" onClick={redirectOnClick}>Sign In</button>}
          </div>
        </nav>
      </header>
      <main className="app-main"><Outlet /></main>
      <footer className="site-footer">SuperMock <span>·</span> API mocking workspace</footer>
    </div></ShortcutProvider>
  )
}

export const Route = createRootRouteWithContext<MyRouterContext>()({
  component: RootLayout,
})
