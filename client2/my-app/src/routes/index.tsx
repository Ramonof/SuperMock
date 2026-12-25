import { createFileRoute, Link } from '@tanstack/react-router'
import { LuArrowRight, LuBookOpen, LuWorkflow, LuTerminal, LuScanSearch } from 'react-icons/lu'
import ResponsePreview from '@/components/generic/ResponsePreview'
import { BASE_URL } from '@/main'

export const Route = createFileRoute('/')({ component: Index })

function Index() {
  const {auth} = Route.useRouteContext()
  return (
    <div className="page-wrap home-page">
      <section className="home-hero">
        <div className="home-copy">
          <span className="eyebrow">REST · GraphQL · gRPC</span>
          <h1>Mock your API.<br /><span>Test every case.</span></h1>
          <p>Build a working endpoint, simulate errors and inspect requests while your team develops the real service.</p>
          <div className="hero-actions">
            <Link to="/projects" className="primary-link">{auth.isAuthenticated ? 'Open projects' : 'Get started'} <LuArrowRight /></Link>
            <a className="secondary-link" href={BASE_URL.replace(/\/api\/v1\/?$/, '') + '/sandboxes'}><LuTerminal /> Try a sandbox</a>
          </div>
        </div>
        <ResponsePreview />
      </section>
      <nav className="start-grid" aria-label="Getting started">
        <Link to="/about/stubs"><LuWorkflow /><h2>Create a stub <LuArrowRight /></h2><p>Match a request and choose the response your client receives.</p></Link>
        <Link to="/projects"><LuScanSearch /><h2>Import an API <LuArrowRight /></h2><p>Open a project to import OpenAPI, Postman, HAR or WireMock files.</p></Link>
        <Link to="/about/overview"><LuBookOpen /><h2>Explore the workspace <LuArrowRight /></h2><p>Learn how to share projects, record traffic and test scenarios.</p></Link>
      </nav>
    </div>
  )
}
