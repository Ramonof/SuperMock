import { useState } from "react"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { BASE_URL } from "@/main"
import apiClient from "@/utils/request"

type Status = { id?: string; createdAt?: string; linked?: boolean }

export default function APIToken({ userId }: { userId: number }) {
  const client = useQueryClient()
  const key = ["api-token-status", userId]
  const base = BASE_URL + "/users/" + userId
  const url = base + "/api-token"
  const [busy, setBusy] = useState(false)
  const [secret, setSecret] = useState("")
  const [message, setMessage] = useState("")
  const [error, setError] = useState("")
  const status = useQuery<Status>({
    queryKey: key, gcTime: 0, retry: false, refetchOnWindowFocus: false,
    queryFn: async ({ signal }) => (await apiClient({ url, signal })).data,
  })

  async function issue() {
    if (busy || !status.data) return
    if (status.data.id && !window.confirm("Replace the current API token? Any integration using it will lose access immediately.")) return
    setBusy(true)
    setError("")
    setMessage("")
    setSecret("")
    try {
      const { data } = await apiClient({ url: base + "/regenerate-api-token", method: "POST", data: {} })
      // Never retain the new secret in the shared query cache.
      client.setQueryData(key, { id: data.id, createdAt: data.createdAt, linked: data.linked })
      setSecret(data.apiToken)
    } catch {
      setError("Could not confirm token creation. Check the current token status before retrying.")
      await status.refetch()
    } finally { setBusy(false) }
  }

  async function revoke() {
    const id = status.data?.id
    if (busy || !id || !window.confirm("Revoke this token? Integrations using it will lose access immediately.")) return
    setBusy(true)
    setError("")
    setMessage("")
    setSecret("")
    try {
      await apiClient({ url, method: "DELETE", params: { id } })
      client.setQueryData(key, {})
      setMessage("API token revoked.")
    } catch {
      setError("Could not revoke this token. Check the current token status.")
      await status.refetch()
    } finally { setBusy(false) }
  }

  async function copy() {
    try {
      await navigator.clipboard.writeText(secret)
      setMessage("Copied to clipboard.")
    } catch {
      setMessage("Select the token and copy it manually.")
    }
  }

  return <section className="surface-card dashboard-card api-token" aria-labelledby="token-title">
    <h2 className="section-title" id="token-title">Personal API token</h2>
    <p className="section-copy">Use this token as <code>SUPERMOCK_TOKEN</code> in the CLI. It has your workspace permissions and stays valid until revoked or replaced.</p>
    {status.isError ? <p role="alert">Could not load token status. <button onClick={() => void status.refetch()}>Retry</button></p>
      : !status.data ? <p role="status">Loading token status…</p> : <>
        {status.data.id && <p>Created {new Date(status.data.createdAt!).toLocaleString()}
          {status.data.linked && " · Revoked when SSO is unlinked"}</p>}
        {secret && <div className="token-secret">
          <label>New API token<input value={secret} readOnly autoComplete="off" spellCheck={false}
            onFocus={event => event.currentTarget.select()} /></label>
          <p>Save it now. You cannot view it again after leaving this page.</p>
          <button type="button" onClick={() => void copy()}>Copy token</button>
          <button type="button" onClick={() => { setSecret(""); setMessage("") }}>Hide token</button>
        </div>}
        {!secret && <button type="button" className="primary-action" disabled={busy} onClick={() => void issue()}>
          {status.data.id ? "Replace API token" : "Create API token"}
        </button>}
        {status.data.id && <button type="button" disabled={busy} onClick={() => void revoke()}>Revoke token</button>}
      </>}
    {message && <p role="status">{message}</p>}
    {error && <p role="alert">{error}</p>}
  </section>
}
