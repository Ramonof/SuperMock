import { Link } from '@tanstack/react-router'
import { LuPlus } from 'react-icons/lu'

const StubsInfo = ({ ProjectId }: { ProjectId: string }) => (
	<div className="stub-page-heading">
		<div>
			<span className="eyebrow">REST workspace</span>
			<h2 className="page-title">Request <span className="gradient-text">stubs</span></h2>
			<p className="page-lede">Define what your API returns for each method and path.</p>
		</div>
		<Link className="primary-link" to="/project/$projectId/rest/stubs/create" params={{ projectId: ProjectId }}>
			<LuPlus /> Add stub
		</Link>
	</div>
)

export default StubsInfo
