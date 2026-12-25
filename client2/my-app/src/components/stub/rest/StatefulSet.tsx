import { Button, Modal, ModalBody, ModalCloseButton, ModalContent, ModalFooter, ModalHeader, ModalOverlay, Stack } from '@chakra-ui/react'
import { isAxiosError } from 'axios'
import { useState } from 'react'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'
import { operations, statefulMappings, type Operation } from './generateStatefulMappings'

const choices = Object.keys(operations) as Operation[]

export default function StatefulSet({ project, refresh, compact }: { compact?: boolean; project: string; refresh: () => Promise<void> }) {
    const [open, setOpen] = useState(false)
    const [busy, setBusy] = useState(false)
    const [path, setPath] = useState('/items')
    const [request, setRequest] = useState('{"name":"Tea"}')
    const [response, setResponse] = useState('{"id":"1","name":"Tea"}')
    const [identifier, setIdentifier] = useState('id')
    const [selected, setSelected] = useState(choices)
    const [error, setError] = useState('')
    const [message, setMessage] = useState('')
    async function create() {
        setError('')
        setBusy(true)
        try {
            const mappings = statefulMappings(path.trim(), request, response, identifier, selected)
            const { data } = await apiClient<{ imported: number }>({ method: 'POST',
                url: BASE_URL + `/projects/${project}/wiremock`, data: { mappings } })
            setOpen(false)
            setMessage(`Created ${data.imported} stateful stubs for ${path.trim()}.`)
            try { await refresh() } catch { setMessage(`Stubs created for ${path.trim()}. Reload to see them.`) }
        } catch (err) {
            setError(isAxiosError(err) && typeof err.response?.data === 'string' ? err.response.data.trim() :
                err instanceof Error ? err.message : 'Could not create the stateful set.')
        } finally { setBusy(false) }
    }
    const close = () => { if (!busy) setOpen(false) }
    return <>
        <Button aria-label="Create stateful set" onClick={() => { setError(''); setMessage(''); setOpen(true) }}>
            {compact ? 'Stateful set' : 'Create stateful set'}
        </Button>
        {message && <span role="status">{message}</span>}
        <Modal isOpen={open} onClose={close} size="lg" scrollBehavior="inside">
            <ModalOverlay />
            <ModalContent>
                <ModalHeader>Create stateful endpoint set</ModalHeader><ModalCloseButton disabled={busy} />
                <ModalBody><Stack spacing={3}>
                    <label>Collection path <input value={path} onChange={e => setPath(e.target.value)} /></label>
                    <label>Sample POST request <textarea value={request} onChange={e => setRequest(e.target.value)} /></label>
                    <label>Sample resource response <textarea value={response} onChange={e => setResponse(e.target.value)} /></label>
                    <label>Response field for the generated UUID <input value={identifier} onChange={e => setIdentifier(e.target.value)} /></label>
                    <fieldset><legend>Operations</legend><Stack>
                        {choices.map(key => <label key={key}><input type="checkbox" checked={selected.includes(key)}
                            onChange={e => setSelected(e.target.checked ? [...selected, key] : selected.filter(op => op !== key))} /> {operations[key]}</label>)}
                    </Stack></fieldset>
                    {error && <span role="alert">{error}</span>}
                </Stack></ModalBody>
                <ModalFooter gap={2}><Button isDisabled={busy} onClick={close}>Cancel</Button>
                    <Button isLoading={busy} onClick={() => void create()}>Create selected stubs</Button></ModalFooter>
            </ModalContent>
        </Modal>
    </>
}
