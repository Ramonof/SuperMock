import { Link, Navigate } from '@tanstack/react-router'
import { LuBookOpen, LuCirclePlus } from 'react-icons/lu'

type Props = {
  projectId: string
  first?: number
  loading: boolean
  failed: boolean
  retry: () => void
}

export default function StubLanding({ projectId, first, loading, failed, retry }: Props) {
  if (loading) return <div className="endpoint-editor stub-landing" role="status">Loading stubs…</div>
  if (failed) return <div className="endpoint-editor stub-landing" role="alert">
    <h2>Could not load stubs</h2>
    <button type="button" className="primary-link" onClick={retry}>Try again</button>
  </div>
  if (first != null) return <Navigate replace to="/project/$projectId/rest/stubs/$stubId"
    params={{ projectId, stubId: String(first) }} />

  return <section className="endpoint-editor stub-landing" aria-labelledby="no-stubs">
    <h2 id="no-stubs">No request stubs yet</h2>
    <svg viewBox="0 0 220 134" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="2" strokeLinejoin="round" strokeLinecap="round">
      <ellipse cx="110" cy="69" rx="99" ry="33" transform="rotate(-18 110 69)" strokeDasharray="3 7" opacity=".45" />
      <path d="M28 36h12m-6-6v12m142 56h14m-7-7v14M151 16h8m-4-4v8" />
      <g fill="var(--primary-soft)">
        <path d="m51 87 54-26 55 26-55 28z" />
        <path d="m51 68 54-26 55 26-55 28z" />
        <path d="m51 49 54-26 55 26-55 28z" fill="var(--panel-solid)" />
      </g>
      <path d="m92 45-9 5 9 4m26-9 9 5-9 4m-18 3 10-16" strokeWidth="3" />
      <circle cx="169" cy="58" r="16" fill="var(--primary)" stroke="var(--primary)" />
      <path d="M162 58h14m-7-7v14" stroke="var(--panel-solid)" strokeWidth="3" />
    </svg>
    <p>Create a stub to choose which requests to match and what your API should return.</p>
    <div>
      <Link className="primary-link" to="/project/$projectId/rest/stubs/create" params={{projectId}}><LuCirclePlus /> New stub</Link>
      <Link to="/about/stubs"><LuBookOpen /> Documentation</Link>
    </div>
  </section>
}
