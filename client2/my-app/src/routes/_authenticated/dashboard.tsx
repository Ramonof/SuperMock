import WorkspaceUsage from '@/components/generic/WorkspaceUsage'
import Organisation from '@/components/generic/Organisation'
import APIToken from '@/components/generic/APIToken'
import ContactPreferences from '@/components/generic/ContactPreferences'
import { createFileRoute, Link } from '@tanstack/react-router'

export const Route = createFileRoute('/_authenticated/dashboard')({ component: DashboardComponent })

function DashboardComponent() {
  const { auth } = Route.useRouteContext()

  return (
    <section className="page-wrap page-wrap--narrow">
      <div className="page-intro">
        <span className="eyebrow">My profile</span>
        <h1 className="page-title">{auth.user?.user}</h1>
        <p className="page-lede">Manage contact preferences, workspace membership and API access.</p>
      </div>
      <div className="dashboard-grid">
        {auth.user && <ContactPreferences userId={auth.user.id} key={auth.user.id} />}
        {auth.user && <Organisation admin={auth.user.role === 'admin'} userId={auth.user.id} key={'org-' + auth.user.id} />}
        {auth.user && <APIToken userId={auth.user.id} key={'token-' + auth.user.id} />}
        <div className="surface-card dashboard-card">
          <div className="empty-state__mark">SM</div>
          <h2 className="section-title">Continue building</h2>
          <p className="section-copy">Open your projects to manage endpoints, response data, and API behavior.</p>
          <Link className="primary-link" to="/projects">View projects <span aria-hidden="true">→</span></Link>
        </div>
        {auth.user && <WorkspaceUsage userId={auth.user.id} />}
      </div>
    </section>
  )
}
