import { useState } from 'react'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'
import { CSVColumnFields, csvColumns, type CSVColumnTypes } from './CSVColumnFields'

afterEach(cleanup)

it('reads CSV headings with BOM, escaped quotes, commas and line breaks', () => {
    expect(csvColumns('\uFEFF\r\nID,"Cost, EUR","say ""hi""","two\r\nlines"\r\n1,2,3,4')).toEqual(['id', 'cost, eur', 'say "hi"', 'two\nlines'])
    expect(() => csvColumns('a,A\n1,2')).toThrow()
    expect(() => csvColumns('"unfinished')).toThrow()
})

it('edits formats and restores the default string column', () => {
    function Editor() {
        const [schema, setSchema] = useState<CSVColumnTypes>({})
        return <><CSVColumnFields columns={['when','__proto__']} schema={schema} onChange={setSchema} />
            <output>{JSON.stringify(schema)}</output></>
    }
    render(<Editor />)
    const select = screen.getByLabelText('Type of when')
    fireEvent.change(select, {target:{value:'DATE'}})
    fireEvent.change(screen.getByLabelText('Format for when'), {target:{value:'dd/MM/yyyy'}})
    expect(screen.getByRole('status').textContent).toContain('dd/MM/yyyy')
    fireEvent.change(select, {target:{value:'STRING'}})
    fireEvent.change(screen.getByLabelText('Type of __proto__'), {target:{value:'INTEGER'}})
    expect(screen.getByRole('status').textContent).toBe('{"__proto__":{"type":"INTEGER"}}')
    expect(screen.queryByLabelText('Format for when')).toBeNull()
})
