import { useState } from 'react'
import { LuTerminal } from 'react-icons/lu'
import { Help } from '@/components/stub/rest/WorkspaceHelp'
import { BASE_URL } from '@/main'

export function projectCommands(base: string, id: string) {
  // Never interpolate project names, usernames or browser credentials into shell text.
  if (!/^[1-9]\d{0,9}$/.test(id) || Number(id) > 2147483647) return
  let url: URL
  try { url = new URL(base) } catch { return }
  if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password ||
      url.search || url.hash || !/\/api\/v1\/?$/.test(url.pathname)) return
  const server = url.origin + url.pathname.replace(/\/api\/v1\/?$/, '')
  // Single quotes protect one literal argument in PowerShell and POSIX shells.
  if (!/^[a-zA-Z0-9:/._%~[\]-]+$/.test(server)) return
  const directory = '.wiremock-' + id
  return {
    login: "supermock login --api '" + server + "'",
    start: `supermock mock-apis pull ${id} --api '${server}' --wiremock-dir ${directory} && supermock run --wiremock-dir ${directory}`,
  }
}

export default function RunViaCLI({ project }: { project: string }) {
  const [open, setOpen] = useState(false)
  const [feedback, setFeedback] = useState('')
  const commands = projectCommands(BASE_URL, project)
  async function copy(text: string, message: string) {
    try {
      await navigator.clipboard.writeText(text)
      setFeedback(message)
    } catch {
      setFeedback('Clipboard unavailable. Select and copy the command manually.')
    }
  }
  return <>
    <button type="button" className="http-toggle" aria-expanded={open} aria-controls="cli-launch"
      onClick={() => { setOpen(!open); setFeedback('') }}><LuTerminal /> Run via CLI</button>
    {open && <section id="cli-launch" className="http-panel" aria-label="Run via CLI">
      {!commands ? <p role="alert">Check the project ID and API base URL before generating commands.</p> : <>
        <p>Use the SuperMock CLI in PowerShell 7+ or a POSIX shell. Sign in if needed. <Help topic="cli" /></p>
        <pre aria-label="CLI login command">{commands.login}</pre>
        <button type="button" onClick={() => copy(commands.login, 'Login command copied.')}>Copy login command</button>
        <p>Run in a new working directory. The CLI downloads the project and starts local services only if the download succeeds.</p>
        <pre aria-label="CLI run command">{commands.start}</pre>
        <button type="button" onClick={() => copy(commands.start, 'Run command copied.')}>Copy run command</button>
        {feedback && <p role="status">{feedback}</p>}
      </>}
    </section>}
  </>
}
