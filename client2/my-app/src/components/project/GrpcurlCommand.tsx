import { useState } from 'react'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'

type Props = { project: string; method: string; body: string; headers: string }
type Shell = 'PowerShell' | 'POSIX'

function commandFor({ project, method, body, headers }: Props, endpoint: string, tls: boolean, shell: Shell) {
    if (!method) throw new Error('Select a project method.')
    const addr = /^(?:[a-z0-9][a-z0-9.-]*|\[[a-f0-9:]+\]):(\d+)$/i.exec(endpoint)
    if (!addr || Number(addr[1]) < 1 || Number(addr[1]) > 65535) throw new Error('Enter the gRPC host and port.')
    const metadata = JSON.parse(headers.trim() || '{}')
    if (!metadata || typeof metadata !== 'object' || Array.isArray(metadata)) throw new Error('Enter metadata as a JSON object.')
    const quote = (s: string) => "'" + s.replace(/'/g, shell === 'PowerShell' ? "''" : "'\"'\"'") + "'"
    const args = ['grpcurl']
    if (!tls) args.push('-plaintext')
    args.push('-protoset', quote(method + '.protoset'), '-H', quote('x-project-id: ' + project))
    for (const [name, values] of Object.entries(metadata)) {
        const key = name.toLowerCase()
        if (!/^[a-z0-9_.-]+$/.test(key) || key.startsWith('grpc-') || ['content-type','te','user-agent','x-project-id'].includes(key)) {
            throw new Error('Invalid or reserved metadata name.')
        }
        if (!Array.isArray(values)) throw new Error('Each metadata field needs a list of strings.')
        for (const v of values) {
            if (typeof v !== 'string' || /[^ -~]/.test(v)) throw new Error('Metadata values must be printable ASCII strings.')
            args.push('-H', quote(key + ': ' + v))
        }
    }
    const input = body.trim() || '{}'
    JSON.parse(input)
    // Keep the user's JSON number literals. ASCII JSON also survives a Windows console pipeline.
    const ascii = input.replace(/[^\x00-\x7f]/g, c => '\\u' + c.charCodeAt(0).toString(16).padStart(4, '0'))
    const dot = method.lastIndexOf('.')
    args.push('-d', shell === 'PowerShell' ? "'@'" : quote(input), quote(endpoint), quote(method.slice(0, dot) + '/' + method.slice(dot + 1)))
    return (shell === 'PowerShell' ? quote(ascii) + ' | ' : '') + args.join(' ')
}

export default function GrpcurlCommand(props: Props) {
    const [endpoint, setEndpoint] = useState(() => window.location.hostname + ':50051')
    const [tls, setTls] = useState(false)
    const [shell, setShell] = useState<Shell>(() => /Windows/i.test(navigator.userAgent) ? 'PowerShell' : 'POSIX')
    const [copied, setCopied] = useState('')
    const [error, setError] = useState('')
    let command = '', validation = ''
    try { command = commandFor(props, endpoint, tls, shell) }
    catch (e) { validation = e instanceof SyntaxError ? 'Enter valid request and metadata JSON.' : (e as Error).message }
    const download = async () => {
        setError('')
        try {
            const result = await apiClient({ url: BASE_URL + `/projects/${props.project}/grpc/methods/${encodeURIComponent(props.method)}/descriptor`, responseType: 'blob' })
            const link = document.createElement('a')
            link.href = URL.createObjectURL(result.data)
            link.download = props.method + '.protoset'
            link.click()
            setTimeout(() => URL.revokeObjectURL(link.href), 1000)
        } catch { setError('Could not download the schema.') }
    }
    return <div>
        <label>gRPC endpoint <input value={endpoint} onChange={e => setEndpoint(e.target.value)} /></label>
        <label><input type="checkbox" checked={tls} onChange={e => setTls(e.target.checked)} /> Use TLS</label>
        <label>Terminal <select aria-label="Terminal" value={shell} onChange={e => setShell(e.target.value as Shell)}>
            <option value="PowerShell">PowerShell 7.3+</option><option value="POSIX">POSIX shell</option>
        </select></label>
        <p>Download the schema and run the command in the same directory.</p>
        <button type="button" disabled={!props.method} onClick={download}>Download grpcurl schema</button>
        {validation && <p role="alert">{validation}</p>}
        {command && <pre aria-label="grpcurl command">{command}</pre>}
        <button type="button" disabled={!command} onClick={async () => {
            setError('')
            try { await navigator.clipboard.writeText(command); setCopied(command) }
            catch { setError('Clipboard unavailable. Select and copy the command above.') }
        }}>Copy grpcurl command</button>
        {command && command === copied && <p role="status">Command copied.</p>}
        {error && <p role="alert">{error}</p>}
    </div>
}
