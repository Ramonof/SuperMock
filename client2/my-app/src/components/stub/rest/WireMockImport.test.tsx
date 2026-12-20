import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import WireMockImport from './WireMockImport'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/utils/request', () => ({ default: request }))
vi.mock('@/main', () => ({ BASE_URL: '/api/v1' }))
afterEach(() => { cleanup(); request.mockReset() })

it('sends the ZIP unchanged, refreshes the list and reports the imported count', async () => {
    const refresh = vi.fn().mockResolvedValue(undefined)
    request.mockResolvedValue({ data: { imported: 2 } })
    render(<WireMockImport project="7" refresh={refresh} />)
    const zip = new File(['payload'], 'PROJECT.ZIP')
    fireEvent.change(screen.getByLabelText('WireMock JSON or ZIP file'), { target: { files: [zip] } })
    await screen.findByText('Imported 2 WireMock mappings.')
    expect(request).toHaveBeenCalledWith({
        url: '/api/v1/projects/7/wiremock', method: 'POST', data: zip, headers: { 'Content-Type': 'application/zip' },
    })
    expect(refresh).toHaveBeenCalledOnce()
})

it('opens the directory picker only from the folder button', () => {
    render(<WireMockImport project="7" refresh={vi.fn()} />)
    const folder = screen.getByLabelText('WireMock project folder')
    const file = screen.getByLabelText('WireMock JSON or ZIP file')
    expect(folder.hasAttribute('webkitdirectory')).toBe(true)
    expect(file.hasAttribute('webkitdirectory')).toBe(false)
    const click = vi.spyOn(folder, 'click')
    fireEvent.click(screen.getByRole('button', { name: 'Import WireMock folder' }))
    expect(click).toHaveBeenCalledOnce()
})

it('rejects folders without mappings and accepts a corrected selection', async () => {
    const refresh = vi.fn().mockResolvedValue(undefined)
    request.mockResolvedValue({ data: { imported: 1 } })
    render(<WireMockImport project="2" refresh={refresh} />)
    const picker = screen.getByLabelText('WireMock project folder')
    function file(path: string) {
        const f = new File(['payload'], path.split('/').pop()!)
        Object.defineProperty(f, 'webkitRelativePath', { value: 'my-project/' + path })
        return f
    }
    const other = file('config/local.env')
    fireEvent.change(picker, { target: { files: [other] } })
    expect((await screen.findByRole('alert')).textContent).toContain('mappings')
    expect(request).not.toHaveBeenCalled()
    fireEvent.change(picker, { target: { files: [other, file('mappings/get.json'), file('__files/items/a.bin')] } })
    await screen.findByText('Imported 1 WireMock mapping.')
    expect(Array.from(request.mock.calls[0][0].data.keys())).toEqual(['mappings/get.json', '__files/items/a.bin'])
})

it('reads every batch from a dropped directory and skips unrelated directories', async () => {
    function directory(name: string, batches: unknown[][]) {
        return { name, isDirectory: true, createReader: () => ({
            readEntries: (accept: (items: unknown[]) => void) => accept(batches.shift() ?? []),
        }) }
    }
    const json = { name: 'one.json', isFile: true, file: (accept: (f: File) => void) => accept(new File(['{}'], 'one.json')) }
    const unrelated = { name: 'config', isDirectory: true, createReader: vi.fn() }
    const folder = directory('project', [[unrelated], [directory('mappings', [[json]])]])
    request.mockResolvedValue({ data: { imported: 1 } })
    render(<WireMockImport project="3" refresh={vi.fn().mockResolvedValue(undefined)} />)
    fireEvent.drop(screen.getByRole('button', { name: 'Import WireMock folder' }), {
        dataTransfer: { items: [{ kind: 'file', webkitGetAsEntry: () => folder }] },
    })
    await screen.findByText('Imported 1 WireMock mapping.')
    expect(Array.from(request.mock.calls[0][0].data.keys())).toEqual(['mappings/one.json'])
    expect(unrelated.createReader).not.toHaveBeenCalled()
})
