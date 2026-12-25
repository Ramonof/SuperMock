import { LuBraces, LuCable, LuNetwork, LuArrowUpRight, LuChevronDown, LuChevronUp, LuListChecks } from 'react-icons/lu'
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
        <div className="project-module-grid">
            <Link className="module-card" to="/project/$projectId/rest/stubs" params={{projectId: ProjectId}}>
                <LuBraces /><h2>REST API <LuArrowUpRight /></h2>
                <p>Match requests, return responses and record traffic.</p>
            </Link>
            <button type="button" className="module-card" aria-label="gRPC stubs" aria-expanded={showGrpc} onClick={() => setShowGrpc(!showGrpc)}>
                <LuCable /><span className="module-title">gRPC {showGrpc ? <LuChevronUp /> : <LuChevronDown />}</span>
                <span>Import a descriptor and configure method responses.</span>
            </button>
            <Link className="module-card" to="/project/$projectId/rest/stubs" hash="graphql" params={{projectId:ProjectId}}>
                <LuNetwork /><h2>GraphQL <LuArrowUpRight /></h2>
                <p>Manage schemas, generate stubs and validate queries.</p>
            </Link>
            <Link className="module-card" to="/project/$projectId/rest/stubs" hash="request-log" params={{projectId:ProjectId}}>
                <LuListChecks /><h2>Request log <LuArrowUpRight /></h2>
                <p>Review matches, misses and recorded responses.</p>
            </Link>
        </div>
		{showGrpc && <GrpcStubs key={ProjectId} project={ProjectId} />}
		<section className="project-tools"><h2>Access &amp; history</h2><ProjectSharing project={ProjectId} />
		<StubAuditHistory key={`audit-${ProjectId}`} project={ProjectId} />
		<ProjectVersions key={`versions-${ProjectId}`} project={ProjectId} />
        </section>
    </>
    )
}
export default ProjectInfo
