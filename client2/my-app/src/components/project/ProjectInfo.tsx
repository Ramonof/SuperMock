import { useProjectLinks } from './useProjectLinks'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import GrpcStubs from './GrpcStubs'
import StubAuditHistory from './StubAuditHistory'
import ProjectVersions from './ProjectVersions'
import ProjectSharing from './ProjectSharing'

const ProjectInfo = ({ ProjectId }: { ProjectId: string }) => {
	const [showGrpc, setShowGrpc] = useState(false)
	useProjectLinks(ProjectId, !showGrpc)
	return (
	<>
		<div className="project-heading">
			<div>
				<span className="eyebrow">Project workspace</span>
				<h2 className="page-title">Choose a mock <span className="gradient-text">service.</span></h2>
			</div>
		</div>
		<div className="project-module-grid">
			<Link className="module-card" to="/project/$projectId/rest/stubs" params={{ projectId: ProjectId }}>
				<div className="module-card__top"><span className="module-card__icon">REST</span><span className="module-card__arrow">↗</span></div>
				<h2>REST API</h2>
				<p>Build request matchers and configure complete HTTP responses.</p>
			</Link>
			<button type="button" className="module-card" aria-label="gRPC stubs" aria-expanded={showGrpc} onClick={() => setShowGrpc(!showGrpc)}>
				<span className="module-card__icon">gRPC</span>
				<span>Configure method responses and status codes.</span>
			</button>
			<div className="module-card" aria-disabled="true">
				<div className="module-card__top"><span className="module-card__icon">MQ</span><span className="module-card__arrow">···</span></div>
				<h2>Event streams</h2>
				<p>Kafka and asynchronous API mocks are coming later.</p>
			</div>
		</div>
		{showGrpc && <GrpcStubs key={ProjectId} project={ProjectId} />}
		<ProjectSharing project={ProjectId} />
		<StubAuditHistory key={`audit-${ProjectId}`} project={ProjectId} />
		<ProjectVersions key={`versions-${ProjectId}`} project={ProjectId} />
		<div className="surface-card surface-card--flat project-meta-card">
			<p>Project ID <strong>#{ProjectId}</strong> <span>·</span> Manage REST endpoints and response behavior from this workspace.</p>
		</div>
	</>
)
}

export default ProjectInfo
