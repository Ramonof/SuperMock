import { createFileRoute } from '@tanstack/react-router'

const comparison = [
  ['Getting started', 'Configure mocks in code or scripts', 'Create and edit mocks in a web workspace'],
  ['API definitions', 'OpenAPI import is not built in', 'Import and export OpenAPI'],
  ['Response behavior', 'Basic request matching', 'Status, headers, body, delay, query matching, sequences'],
  ['Request visibility', 'Depends on local tooling', 'View recent stub request outcomes'],
  ['Sharing', 'Coordinate mock files manually', 'Organize endpoints inside shared projects'],
]

function RouteComponent() {
  return (
    <article>
      <span className="eyebrow">Compare approaches</span>
      <h1 className="page-title">SuperMock and <span className="gradient-text">WireMock OSS</span></h1>
      <p className="page-lede">A quick view of the workflows available in this project today.</p>
      <div className="table-scroll" role="region" aria-label="Comparison" tabIndex={0}><table className="comparison-table">
        <thead><tr><th>Workflow</th><th>WireMock OSS</th><th>SuperMock</th></tr></thead>
        <tbody>{comparison.map(([area, wiremock, supermock]) => <tr key={area}><th scope="row">{area}</th><td>{wiremock}</td><td>{supermock}</td></tr>)}</tbody>
      </table></div>
    </article>
  )
}

export const Route = createFileRoute('/about/comparison')({ component: RouteComponent })
