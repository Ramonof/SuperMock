import { createFileRoute, Link, Outlet } from '@tanstack/react-router'

export const Route = createFileRoute('/about')({ component: About })

function About() {
  return (
    <section className="about-layout">
      <nav className="about-nav" aria-label="About SuperMock">
        <Link to="/about/overview" activeProps={{ className: 'active' }}>Overview</Link>
        <Link to="/about/stubs" activeProps={{ className: 'active' }}>Request stubs</Link>
        <Link to="/about/comparison" activeProps={{ className: 'active' }}>Comparison</Link>
      </nav>
      <div className="about-content"><Outlet /></div>
    </section>
  )
}
