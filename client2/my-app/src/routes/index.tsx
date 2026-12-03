import { createFileRoute, Link } from '@tanstack/react-router'
import { LuArrowRight, LuBraces, LuGitBranch, LuZap } from 'react-icons/lu'

export const Route = createFileRoute('/')({ component: Index })

function Index() {
  return (
    <div className="page-wrap home-page">
      <section className="home-hero">
        <div className="home-hero__copy">
          <span className="eyebrow">API sandbox for your team</span>
          <h1>Make your API feel <span className="gradient-text">real</span> before it exists.</h1>
          <p>Design endpoints, shape responses, and keep frontend work moving while services are still in progress.</p>
          <div className="hero-actions">
            <Link to="/projects" className="primary-link">Open projects <LuArrowRight /></Link>
            <Link to="/about" className="secondary-link">Explore SuperMock</Link>
          </div>
        </div>
        <div className="hero-art" aria-label="Example API response preview">
          <div className="hero-orbit" />
          <div className="api-window">
            <div className="api-window__top"><i /><i /><i /><span className="api-window__path">GET /api/v1/orders</span></div>
            <div className="api-window__body">
              <div>{'{'}</div>
              <div>&nbsp;&nbsp;<em>"status"</em>: <strong>"ready"</strong>,</div>
              <div>&nbsp;&nbsp;<em>"items"</em>: [</div>
              <div>&nbsp;&nbsp;&nbsp;&nbsp;{'{'} <em>"id"</em>: <strong>"ord_1042"</strong>, <em>"total"</em>: <strong>84.50</strong> {'}'}</div>
              <div>&nbsp;&nbsp;]</div>
              <div>{'}'}</div>
            </div>
          </div>
          <div className="hero-status"><span /> Mock endpoint responding</div>
        </div>
      </section>

      <section className="feature-grid" aria-label="Platform benefits">
        <article className="feature-card">
          <div className="feature-icon"><LuZap /></div>
          <h2>Keep work unblocked</h2>
          <p>Build against realistic API behavior before the backend is ready.</p>
        </article>
        <article className="feature-card">
          <div className="feature-icon"><LuBraces /></div>
          <h2>Shape every response</h2>
          <p>Match methods, paths, status codes, headers, and response bodies.</p>
        </article>
        <article className="feature-card">
          <div className="feature-icon"><LuGitBranch /></div>
          <h2>Stay in sync</h2>
          <p>Import and export OpenAPI so mock definitions fit into your workflow.</p>
        </article>
      </section>

      <section className="showcase-section">
        <div>
          <span className="eyebrow">A practical workspace</span>
          <h2 className="page-title">From endpoint idea to a useful mock.</h2>
          <p className="page-lede">Create a project, add a request matcher, and return the response your client needs. Keep the setup clear as your API grows.</p>
          <div className="hero-actions" style={{ marginTop: 22 }}>
            <Link to="/projects" className="primary-link">Start with a project <LuArrowRight /></Link>
          </div>
        </div>
        <img className="showcase-image" src="/main_page.png" alt="SuperMock API workspace" />
      </section>
    </div>
  )
}
