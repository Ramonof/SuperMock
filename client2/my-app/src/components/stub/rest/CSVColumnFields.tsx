export type CSVColumnTypes = Record<string, { type: string; format?: string; locale?: string }>

const types = [
    ['STRING', 'String'], ['INTEGER', 'Integer'], ['DECIMAL', 'Decimal'], ['BOOLEAN', 'Boolean'],
    ['DATE', 'Date'], ['TIME', 'Time'], ['TIME_TZ', 'Time with zone'],
    ['DATETIME', 'Date and time'], ['DATETIME_TZ', 'Date and time with zone'],
]

// Only the header is needed for the picker. The API validates the entire CSV.
export function csvColumns(text: string): string[] {
    const csv = text.replace(/^\uFEFF/, '').replace(/\r\n/g, '\n').replace(/^\n+/, '')
    const columns: string[] = []
    let value = '', quoted = false
    for (let i = 0; i < csv.length; i++) {
        const c = csv[i]
        if (c === '"') {
            if (quoted && csv[i + 1] === '"') { value += '"'; i++ }
            else quoted = !quoted
        } else if (!quoted && c === ',') {
            columns.push(value.trim().toLowerCase())
            value = ''
        } else if (!quoted && c === '\n') {
            break
        } else {
            value += c
        }
    }
    columns.push(value.trim().toLowerCase())
    if (quoted || columns.some(name => !name) || new Set(columns).size !== columns.length || columns.length > 128) {
        throw new Error('CSV requires a header with 1 to 128 unique column names.')
    }
    return columns
}

export function CSVColumnFields({ columns, schema, onChange }: {
    columns: string[]; schema: CSVColumnTypes; onChange: (next: CSVColumnTypes) => void;
}) {
    return <fieldset><legend>Column types</legend>
        {columns.map(name => {
            const spec = schema[name]
            const kind = spec?.type ?? 'STRING'
            return <div key={name}>
                <label>{name} <select aria-label={`Type of ${name}`} value={kind} onChange={e => {
                    if (e.target.value === 'STRING') {
                        const next = { ...schema }
                        delete next[name]
                        onChange(next)
                    } else {
                        onChange({ ...schema, [name]: { type: e.target.value } })
                    }
                }}>{types.map(([type, label]) => <option key={type} value={type}>{label}</option>)}</select></label>
                {(/^(DATE|TIME)/).test(kind) && <>
                    <label>Format for {name} <input placeholder="ISO by default"
                        value={spec?.format ?? ''} onChange={e => onChange({ ...schema, [name]: e.target.value
                            ? { ...spec, format: e.target.value } : { type: kind } })} /></label>
                    {spec?.format && <label>Locale for {name} <input placeholder="en-US" maxLength={128}
                        value={spec.locale ?? ''} onChange={e => onChange({ ...schema,
                            [name]: { ...spec, locale: e.target.value || undefined } })} /></label>}
                </>}
            </div>
        })}
    </fieldset>
}
