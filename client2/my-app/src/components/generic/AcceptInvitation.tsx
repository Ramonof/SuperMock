import { useState } from "react"
import { BASE_URL } from "@/main"

// Capture the fragment before the router initializes scroll restoration and history.
function takeFragment() {
  if (typeof window === "undefined" || window.location.pathname !== "/login") return
  const values = new URLSearchParams(window.location.hash.slice(1)).getAll("invite")
  if (!values.length) return
  window.history.replaceState(window.history.state, "", "/login")
  return values.length === 1 && /^[\w-]{43}$/.test(values[0]) ? values[0] : ""
}
let initialToken = takeFragment()

export function takeInvitation() {
  const token = initialToken
  initialToken = undefined
  return token
}

export default function AcceptInvitation({token, onDone}: {token: string; onDone: () => void}) {
  const [busy, setBusy] = useState(false)
  const [expired, setExpired] = useState(!token)
  const [error, setError] = useState("")
  async function register(form: HTMLFormElement) {
    if (busy || expired) return
    const fields = new FormData(form)
    const username = String(fields.get("username")).trim()
    const password = String(fields.get("password"))
    const bytes = (value: string) => new TextEncoder().encode(value).length
    if (!username || bytes(username) > 80 || bytes(password) < 12 || bytes(password) > 72) {
      setError("Use a username of up to 80 bytes and a password of 12 to 72 bytes.")
      return
    }
    setBusy(true)
    setError("")
    try {
      const result = await fetch(BASE_URL + "/invitations/accept", {
        method: "POST", cache: "no-store", referrerPolicy: "no-referrer",
        headers: {"Content-Type": "application/json"},
        body: JSON.stringify({invitationToken: token, username, password}),
      })
      if (result.status === 201) return onDone()
      if (result.status === 410) setExpired(true)
      else if (result.status === 409) setError("That username is taken. Choose another.")
      else setError("Could not create your account. Check your details and try again.")
    } catch {
      setError("Could not reach the workspace. Try again.")
    } finally {
      const input = form.elements.namedItem("password")
      if (input instanceof HTMLInputElement) input.value = ""
      setBusy(false)
    }
  }

  return <section className="auth-page">
    <div className="auth-card">
      <span className="eyebrow">Workspace invitation</span>
      <h1>Join SuperMock</h1>
      {expired ? <p role="alert">This invitation is invalid, expired or already used. Ask for a new invitation.</p> :
        <form onSubmit={event => { event.preventDefault(); void register(event.currentTarget) }}>
          {error && <div className="auth-error" role="alert">{error}</div>}
          <label>Choose username <input name="username" autoComplete="username" maxLength={80} required /></label>
          <label>Create password <input type="password" name="password" autoComplete="new-password" maxLength={72} required /></label>
          <p>Use 12 to 72 bytes for your password.</p>
          <button disabled={busy}>{busy ? "Creating account…" : "Join workspace"}</button>
        </form>}
      <a href="/login">Back to sign in</a>
    </div>
  </section>
}
