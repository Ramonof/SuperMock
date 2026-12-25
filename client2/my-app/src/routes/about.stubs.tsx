import { WorkspaceGuide } from '@/components/stub/rest/WorkspaceHelp'
import { createFileRoute, Link } from '@tanstack/react-router'

export const Route = createFileRoute('/about/stubs')({ component: RouteComponent })

function RouteComponent() {
  return (
    <article>
      <span className="eyebrow">Mock behavior</span>
      <h1 className="page-title">Write your first stub</h1>
      <p className="page-lede">A stub matches an HTTP request and returns the configured response. Use method and path to distinguish endpoints, then set status, headers, delay, and body.</p>
      <div className="about-points">
        <div className="about-point"><strong>Request matcher</strong><p>Choose GET and enter /orders/42 as the path.</p></div>
        <div className="about-point"><strong>Full response</strong><p>Set the status to 200, choose JSON and enter <code>{'{"status":"ready"}'}</code>.</p></div>
        <div className="about-point"><strong>Verify the match</strong><p>Save the stub and send GET /orders/42 to the mock URL. Open the request log to check the result.</p></div>
      </div>
      <WorkspaceGuide />
      <Link className="primary-link" to="/projects">Create a mock project <span aria-hidden="true">→</span></Link>
    </article>
  )
}
