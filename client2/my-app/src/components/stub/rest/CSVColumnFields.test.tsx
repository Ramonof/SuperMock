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

it('keeps the locale when editing a date format and clears it with the format or type', () => {
    function Editor() {
        const [schema, setSchema] = useState<CSVColumnTypes>({
            due: { type: 'DATE', format: 'd MMMM yyyy', locale: 'fr-FR' },
            qty: { type: 'INTEGER' },
        })
        return <><CSVColumnFields columns={['due', 'qty']} schema={schema} onChange={setSchema} />
            <output>{JSON.stringify(schema)}</output></>
    }
    render(<Editor />)
    const change = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } })
    const due = () => JSON.parse(screen.getByRole('status').textContent ?? '{}').due
    expect((screen.getByLabelText('Locale for due') as HTMLInputElement).value).toBe('fr-FR')
    expect(screen.queryByLabelText('Locale for qty')).toBeNull()
    change('Locale for due', 'ru-RU')
    change('Format for due', 'd MMM yyyy')
    expect(due()).toEqual({ type: 'DATE', format: 'd MMM yyyy', locale: 'ru-RU' })
    change('Locale for due', '')
    expect(due()).toEqual({ type: 'DATE', format: 'd MMM yyyy' })
    change('Locale for due', 'fr')
    change('Format for due', '')
    expect(due()).toEqual({ type: 'DATE' })
    expect(screen.queryByLabelText('Locale for due')).toBeNull()
    change('Format for due', 'd MMMM yyyy')
    change('Locale for due', 'fr')
    change('Type of due', 'BOOLEAN')
    expect(due()).toEqual({ type: 'BOOLEAN' })
    expect(screen.queryByLabelText('Locale for due')).toBeNull()
})
