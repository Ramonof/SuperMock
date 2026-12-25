import { createFileRoute, Link } from '@tanstack/react-router'

export const Route = createFileRoute('/about/overview')({ component: RouteComponent })

function RouteComponent() {
  return (
    <article>
      <span className="eyebrow">What is SuperMock?</span>
      <h1 className="page-title">Your first mock API</h1>
      <p className="page-lede">Start with a project, then choose REST, GraphQL or gRPC. Each project keeps its own mocks, request history and access settings.</p>
      <div className="about-points">
        <div className="about-point"><strong>01 · Create</strong><p>Choose a template or start with an empty project. Add a subdomain for a stable mock URL.</p></div>
        <div className="about-point"><strong>02 · Test</strong><p>Use the HTTP or gRPC requester and inspect the request log to see which stub matched.</p></div>
        <div className="about-point"><strong>03 · Share</strong><p>Invite a teammate, grant access and use project versions to review changes.</p></div>
      </div>
      <Link className="primary-link" to="/projects">Explore projects <span aria-hidden="true">→</span></Link>
    </article>
  )
}
