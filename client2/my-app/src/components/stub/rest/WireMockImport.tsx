import { Button } from '@chakra-ui/react'
import { isAxiosError } from 'axios'
import { useRef, useState } from 'react'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'

// React's input typings do not include the browser's directory picker attribute in every release.
const directoryPicker = { webkitdirectory: '' }

type Upload = { data: File | FormData; headers?: Record<string, string> }
type FolderFile = { path: string; file: File }

function isProjectFile(path: string) {
    return path.startsWith('__files/') || (path.startsWith('mappings/') && path.toLowerCase().endsWith('.json'))
}

function folderUpload(files: FolderFile[]): Upload {
    const data = new FormData()
    for (const { path, file } of files) {
        if (isProjectFile(path)) data.append(path, file)
    }
    if (!Array.from(data.keys()).some(path => path.startsWith('mappings/'))) {
        throw new Error('Select the project folder containing mappings with at least one JSON file.')
    }
    return { data }
}

async function readDroppedFolder(root: FileSystemEntry | null) {
    if (!root?.isDirectory) throw new Error('Drop a WireMock project folder or use the folder picker.')
    const files: FolderFile[] = []
    async function visit(dir: FileSystemDirectoryEntry, prefix: string) {
        const reader = dir.createReader()
        while (true) {
            const entries = await new Promise<FileSystemEntry[]>((resolve, reject) => reader.readEntries(resolve, reject))
            if (!entries.length) return
            for (const entry of entries) {
                const path = prefix + entry.name
                if (entry.isDirectory && (prefix || path === 'mappings' || path === '__files')) {
                    await visit(entry as FileSystemDirectoryEntry, path + '/')
                } else if (entry.isFile && isProjectFile(path)) {
                    const file = await new Promise<File>((resolve, reject) => (entry as FileSystemFileEntry).file(resolve, reject))
                    files.push({ path, file })
                }
            }
        }
    }
    await visit(root as FileSystemDirectoryEntry, '')
    return folderUpload(files)
}

export default function WireMockImport({ project, refresh }: { project: string; refresh: () => Promise<void> }) {
    const filePicker = useRef<HTMLInputElement>(null)
    const folderPicker = useRef<HTMLInputElement>(null)
    const [busy, setBusy] = useState(false)
    const [error, setError] = useState('')
    const [message, setMessage] = useState('')
    async function submit(prepare: () => Upload | Promise<Upload>) {
        if (busy) return
        setBusy(true)
        setError('')
        setMessage('')
        try {
            const payload = await prepare()
            const { data } = await apiClient<{ imported: number }>({
                url: BASE_URL + `/projects/${project}/wiremock`, method: 'POST', ...payload,
            })
            setMessage(`Imported ${data.imported} WireMock ${data.imported === 1 ? 'mapping' : 'mappings'}.`)
            try { await refresh() }
            catch { setError('Reload the page to see the imported mappings.') }
        } catch (err) {
            const detail = isAxiosError(err) && typeof err.response?.data === 'string' ? err.response.data.trim() : ''
            setError(detail || (err instanceof Error ? err.message : 'WireMock import failed.'))
        } finally {
            setBusy(false)
        }
    }
    return <>
        <Button isDisabled={busy} onClick={() => filePicker.current?.click()}>Import WireMock</Button>
        <input hidden ref={filePicker} type="file" aria-label="WireMock JSON or ZIP file" accept=".json,.zip"
            onChange={event => {
                const file = event.currentTarget.files?.[0]
                event.currentTarget.value = ''
                if (file) void submit(() => ({ data: file, headers: {
                    'Content-Type': file.name.toLowerCase().endsWith('.zip') ? 'application/zip' : 'application/json',
                } }))
            }} />
        <Button isDisabled={busy} onClick={() => folderPicker.current?.click()}
            title="Choose or drop a WireMock project folder" onDragOver={e => e.preventDefault()}
            onDrop={e => {
                e.preventDefault()
                const items = Array.from(e.dataTransfer.items).filter(item => item.kind === 'file')
                const root = items.length === 1 ? items[0].webkitGetAsEntry?.() : null
                void submit(() => readDroppedFolder(root ?? null))
            }}>Import WireMock folder</Button>
        <input hidden ref={folderPicker} type="file" aria-label="WireMock project folder" {...directoryPicker}
            onChange={event => {
                const files = Array.from(event.currentTarget.files ?? [])
                event.currentTarget.value = ''
                if (files.length) void submit(() => folderUpload(files.map(file => ({
                    path: file.webkitRelativePath.split('/').slice(1).join('/'), file,
                }))))
            }} />
        {(busy || message) && <span role="status">{busy ? 'Importing WireMock mappings…' : message}</span>}
        {error && <span role="alert">{error}</span>}
    </>
}
