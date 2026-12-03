import { createFileRoute, Link } from '@tanstack/react-router'

export const Route = createFileRoute('/about/overview')({ component: RouteComponent })

function RouteComponent() {
  return (
    <article>
      <span className="eyebrow">What is SuperMock?</span>
      <h1 className="page-title">Build with APIs before they're <span className="gradient-text">ready.</span></h1>
      <p className="page-lede">SuperMock gives product teams a shared place to define predictable API behavior, unblock client development, and iterate on integrations.</p>
      <div className="about-points">
        <div className="about-point"><strong>Design</strong><p>Set up endpoints and response examples without waiting on a service implementation.</p></div>
        <div className="about-point"><strong>Collaborate</strong><p>Keep mock behavior visible in a project workspace instead of hiding it in local scripts.</p></div>
        <div className="about-point"><strong>Stay compatible</strong><p>Import or export OpenAPI definitions as your API contract evolves.</p></div>
      </div>
      <Link className="primary-link" to="/projects">Explore projects <span aria-hidden="true">→</span></Link>
    </article>
  )
}
