import { useState } from "react"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import apiClient from "@/utils/request"
import AuditDestination from "./AuditDestination"
import { BASE_URL } from "@/main"

type OrganisationInfo = { id: string; name: string }
const url = BASE_URL + "/organisations/"

export default function Organisation({ admin, userId }: { admin: boolean; userId: number }) {
  const client = useQueryClient()
  const key = ["organisation", userId]
  const { data, isError, refetch } = useQuery<OrganisationInfo>({
    queryKey: key, gcTime: 0, retry: false,
    queryFn: async ({ signal }) => (await apiClient({ url: url + "self", signal })).data.organisation,
  })
  const [draft, setDraft] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [result, setResult] = useState<"saved" | "failed">()
  const name = (draft ?? data?.name ?? "").trim()
  const valid = name !== "" && name !== data?.name && Array.from(name).length <= 120

  async function save() {
    if (!admin || !data || busy || !valid) return
    setBusy(true)
    setResult(undefined)
    try {
      const response = await apiClient({ method: "PUT", url: url + data.id, data: { organisation: { name } } })
      client.setQueryData(key, response.data.organisation)
      setDraft(null)
      setResult("saved")
    } catch {
      setResult("failed")
    } finally {
      setBusy(false)
    }
  }

  return <section className="surface-card dashboard-card contact-preferences" aria-labelledby="workspace-title">
    <h2 className="section-title" id="workspace-title">Workspace</h2>
    {isError ? <>
      <p role="alert">Could not load workspace details.</p>
      <button type="button" onClick={() => void refetch()}>Retry</button>
    </> : !data ? <p>Loading workspace…</p> : <>
      <p className="section-copy" style={{ overflowWrap: "anywhere" }}>Workspace ID · {data.id}</p>
      {admin ? <form onSubmit={event => { event.preventDefault(); void save() }}>
        <label>Workspace name
          <input required disabled={busy} value={draft ?? data.name}
            onChange={e => { setDraft(e.target.value); setResult(undefined) }} />
        </label>
        <p className="section-copy">Up to 120 characters. This name appears in audit exports for all projects.</p>
        <button className="primary-action" type="submit" disabled={!valid || busy}>Rename workspace</button>
        {result === "saved" && <p role="status">Workspace renamed.</p>}
        {result === "failed" && <p role="alert">Could not rename the workspace. Check your permissions and try again.</p>}
      </form> : <p style={{ overflowWrap: "anywhere" }}>{data.name}</p>}
    </>}
    {admin && <AuditDestination userId={userId} />}
  </section>
}
