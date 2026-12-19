import { useState } from "react"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import apiClient from "@/utils/request"
import { BASE_URL } from "@/main"

type Profile = { id: number; user: string; role: string; emailAddress: string; marketingOptIn: boolean; shareDirectoryEmail?: boolean }

export default function ContactPreferences({ userId }: { userId: number }) {
  const client = useQueryClient()
  const key = ["user-profile", userId]
  const url = BASE_URL + "/users/" + userId
  const profile = useQuery<Profile>({
    queryKey: key, gcTime: 0, retry: false, refetchOnWindowFocus: false,
    queryFn: async ({ signal }) => (await apiClient({ url, signal })).data,
  })
  const [draft, setDraft] = useState<Profile | null>(null)
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState("")
  const [failed, setFailed] = useState(false)
  const current = draft ?? profile.data

  function edit(next: Profile) {
    setDraft(next)
    setMessage("")
    setFailed(false)
  }

  async function save() {
    if (!draft || busy) return
    const user = { emailAddress: draft.emailAddress.trim(), marketingOptIn: draft.marketingOptIn,
      shareDirectoryEmail: !!draft.shareDirectoryEmail }
    setBusy(true)
    setMessage("")
    setFailed(false)
    try {
      const response = await apiClient({ method: "PUT", url, data: { user } })
      client.setQueryData(key, response.data)
      setDraft(null)
      setMessage("Profile saved.")
    } catch {
      setFailed(true)
      setMessage("Could not save your profile. Check the address and try again.")
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="surface-card dashboard-card contact-preferences" aria-labelledby="contact-title">
      <h2 className="section-title" id="contact-title">Contact preferences</h2>
      {profile.isError ? <>
        <p role="alert">Could not load your profile.</p>
        <button type="button" onClick={() => void profile.refetch()}>Retry</button>
      </> : !current ? <p role="status">Loading profile…</p> :
        <form onSubmit={event => { event.preventDefault(); void save() }}>
          <p className="section-copy">Your sign-in name stays the same. This workspace stores your preferences without sending email.</p>
          <label>Contact email
            <input type="email" autoComplete="email" maxLength={254} required={current.marketingOptIn || !!current.shareDirectoryEmail}
              placeholder="Optional" value={current.emailAddress} disabled={busy}
              onChange={e => edit({ ...current, emailAddress: e.target.value, shareDirectoryEmail: false })} />
          </label>
          <label className="contact-opt-in">
            <input type="checkbox" checked={current.marketingOptIn} disabled={busy}
              onChange={e => edit({ ...current, marketingOptIn: e.target.checked })} />
            I agree to receive marketing emails
          </label>
          <label className="contact-opt-in">
            <input type="checkbox" checked={!!current.shareDirectoryEmail} disabled={busy || !current.emailAddress.trim()}
              onChange={e => edit({ ...current, shareDirectoryEmail: e.target.checked })} />
            Show my email to workspace administrators in the member directory
          </label>
          <button type="submit" className="primary-action" disabled={busy || !draft}>
            {busy ? "Saving…" : "Save profile"}
          </button>
          {message && <p role={failed ? "alert" : "status"}>{message}</p>}
        </form>}
    </section>
  )
}
