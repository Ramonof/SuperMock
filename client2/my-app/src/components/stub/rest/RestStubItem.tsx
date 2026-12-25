import { readUrlMatch } from "./UrlMatchMode"
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'
import { Spinner } from '@chakra-ui/react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { MdDelete } from 'react-icons/md'
import { Link } from '@tanstack/react-router'
import type { RestStub } from './RestStubList'

const RestStubItem = ({ Project: stub, sourceWarning, preview }: { preview?: boolean; Project: RestStub; sourceWarning?: string }) => {
	const queryClient = useQueryClient()
	const { mutate: deleteStub, isPending } = useMutation({
		mutationKey: ['deleteRestStub', stub.id],
		mutationFn: async () => apiClient({
			url: BASE_URL + `/projects/${stub.project_id}/stub/${stub.id}`,
			method: 'DELETE',
		}),
		onSuccess: () => queryClient.invalidateQueries({ queryKey: ['getRestStubs'] }),
		onError: (error: Error) => alert(error.message),
	})

	return (
		<div className="stub-row">
			{!preview && <span className="method-pill" data-method={stub.method}>{stub.method}</span>}
			<Link className="stub-row__link" to="/project/$projectId/rest/stubs/$stubId" params={{ projectId: String(stub.project_id), stubId: String(stub.id) }}>
				<span className="stub-row__name">{stub.name}
                    {sourceWarning && <small className="stub-row__warning">{sourceWarning}</small>}
                </span>
				<span className="stub-row__request">{preview && <span className="method-pill" data-method={stub.method}>{stub.method}</span>}{readUrlMatch(stub).value}</span>
                {preview && <span className="stub-preview" aria-hidden="true">
                    <strong>{stub.response_status || 200}</strong>
                    <code>{['proxy', 'base64', 'file-template', 'mountebank'].includes(stub.type)
                        ? stub.type : stub.response_body?.slice(0, 100).replace(/\s+/g, ' ')}</code>
                </span>}
			</Link>
			{!preview && <button className="stub-delete" type="button" onClick={() => deleteStub()} aria-label={`Delete ${stub.name}`}>
				{isPending ? <Spinner size="xs" /> : <MdDelete size={18} />}
			</button>}
		</div>
	)
}

export default RestStubItem
