import { useState, type FormEvent } from "react"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { isAxiosError } from "axios"
import { BASE_URL } from "@/main"
import apiClient from "@/utils/request"

type Destination = {
  id: string
  bucket: string
  roleArn: string
  lastSuccess?: string
  lastError?: string
  testRequestedAt?: string
  testCompletedAt?: string
  testError?: string
}

const url = BASE_URL + "/organisations/self/audit-destinations"
const waiting = (item?: Destination | null) => Boolean(item?.testRequestedAt && !item.testCompletedAt)

function Settings({ userId }: { userId: number }) {
  const client = useQueryClient()
  const key = ["audit-destination", userId]
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const query = useQuery<Destination | null>({
    queryKey: key, gcTime: 0, retry: false,
    queryFn: async ({ signal }) => {
      const response = await apiClient({ url, signal })
      return response.status === 204 ? null : response.data
    },
    refetchInterval: q => q.state.status === "error" ? false : waiting(q.state.data) ? 2000 : 30000,
  })
  const item = query.data

  async function change(action: "create" | "test" | "delete", event?: FormEvent<HTMLFormElement>) {
    event?.preventDefault()
    if (busy) return
    if (action === "delete" && !window.confirm("Stop delivery to " + item?.bucket +
      " and discard any unsent batch? Objects already in S3 will be kept.")) return
    const fields = event && new FormData(event.currentTarget)
    setBusy(true)
    setError("")
    try {
      await client.cancelQueries({ queryKey: key })
      if (fields) {
        const data = { bucket: String(fields.get("bucket")).trim(), roleArn: String(fields.get("roleArn")).trim() }
        const result = await apiClient({ url, method: "POST", data })
        client.setQueryData(key, result.data)
      } else if (item && action === "test") {
        await apiClient({ url: url + "/" + item.id + "/test", method: "POST" })
        await query.refetch()
      } else if (item && action === "delete") {
        await apiClient({ url: url + "/" + item.id, method: "DELETE" })
        client.setQueryData(key, null)
      }
    } catch (cause) {
      const code = isAxiosError(cause) && cause.response?.status
      if (code === 404 || code === 409 || code === 403) await query.refetch()
      setError(code === 400 ? "Check the S3 bucket name and IAM role ARN." :
        code === 404 || code === 409 ? "The destination changed. Review the latest settings." :
          "Could not update audit delivery. Check your permissions and try again.")
    } finally {
      setBusy(false)
    }
  }

  if (query.isError) return <>
    <p role="alert">Could not load audit delivery settings.</p>
    <button type="button" onClick={() => void query.refetch()}>Retry</button>
  </>
  if (item === undefined) return <p>Loading audit settings…</p>
  return <div className="audit-settings">
    {item ? <>
      <p><strong>S3 bucket</strong> · {item.bucket}</p>
      <p><strong>IAM role</strong> · {item.roleArn}</p>
      <p>{item.lastSuccess ? "Last delivery · " + new Date(item.lastSuccess).toLocaleString() :
        "No audit events delivered yet."}</p>
      {item.lastError && <p role="alert">{item.lastError}</p>}
      {waiting(item) ? <p role="status">Test queued. Waiting for the delivery worker…</p> :
        item.testError ? <p role="alert">{item.testError}</p> :
          item.testCompletedAt && <p role="status">Test file delivered · {new Date(item.testCompletedAt).toLocaleString()}</p>}
      <p className="section-copy">Testing writes test-supermock-integration.txt to this bucket.</p>
      <div className="audit-actions">
        <button type="button" disabled={busy || waiting(item)} onClick={() => void change("test")}>Test destination</button>
        <button type="button" disabled={busy || query.isFetching} onClick={() => void query.refetch()}>Refresh status</button>
        <button type="button" disabled={busy} onClick={() => void change("delete")}>Delete destination</button>
      </div>
      <details>
        <summary>Required AWS permissions</summary>
        <p>Allow the delivery worker to assume the role above. The role needs this S3 policy.</p>
        <pre>{JSON.stringify({ Version: "2012-10-17", Statement: [{ Effect: "Allow", Action: "s3:PutObject",
          Resource: "arn:" + item.roleArn.split(":")[1] + ":s3:::" + item.bucket + "/*" }] }, null, 2)}</pre>
      </details>
    </> : <form onSubmit={event => void change("create", event)}>
      <p className="section-copy">Send all projects’ audit events to Amazon S3, starting with the past seven days.
        Run the audit-delivery worker with -workspace to enable delivery and tests.</p>
      <label>Bucket name<input required name="bucket" maxLength={63} placeholder="company-audit-events" /></label>
      <label>Role ARN<input required name="roleArn" maxLength={600} placeholder="arn:aws:iam::123456789012:role/audit" /></label>
      <button type="submit" disabled={busy} className="primary-action">Save destination</button>
    </form>}
    {error && <p role="alert">{error}</p>}
  </div>
}

export default function AuditDestination({ userId }: { userId: number }) {
  const [open, setOpen] = useState(false)
  return <div className="workspace-audit">
    <button type="button" aria-expanded={open} onClick={() => setOpen(!open)}>Audit events</button>
    {open && <Settings userId={userId} />}
  </div>
}
