import { createFileRoute, Link } from '@tanstack/react-router'

export const Route = createFileRoute('/about/stubs')({ component: RouteComponent })

function RouteComponent() {
  return (
    <article>
      <span className="eyebrow">Mock behavior</span>
      <h1 className="page-title">A useful response for every <span className="gradient-text">request.</span></h1>
      <p className="page-lede">A stub matches an HTTP request and returns the configured response. Use method and path to distinguish endpoints, then set status, headers, delay, and body.</p>
      <div className="about-points">
        <div className="about-point"><strong>Request matcher</strong><p>Match an HTTP method and URL path, with optional query parameters.</p></div>
        <div className="about-point"><strong>Full response</strong><p>Set the status code, response headers, delay, and response body together.</p></div>
        <div className="about-point"><strong>Contract workflow</strong><p>Import or export OpenAPI definitions to keep the mock close to your API spec.</p></div>
      </div>
      <Link className="primary-link" to="/projects">Create a mock project <span aria-hidden="true">→</span></Link>
    </article>
  )
}
