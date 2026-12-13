type Sample = { [key: string]: unknown }
export const operations = {
    create: 'Create resource', list: 'List resources', read: 'Get resource',
    update: 'Replace resource', remove: 'Delete resource', clear: 'Delete collection', fallback: 'Return 404',
}
export type Operation = keyof typeof operations

function isObject(value: unknown): value is Sample {
    return value !== null && typeof value === 'object' && !Array.isArray(value)
}

function sample(text: string, label: string): Sample {
    let value
    try { value = JSON.parse(text) } catch { throw new Error(label + ' must be valid JSON.') }
    if (!isObject(value)) throw new Error(label + ' must be a JSON object.')
    return value
}

// Keep sample text literal even when a key or example contains a template.
function literal(value: unknown): string {
    return JSON.stringify(value).replace(/"(?:\\.|[^"\\])*"/g,
        token => token.replaceAll('{', '\\u007b').replaceAll('}', '\\u007d'))
}

function responseValue(example: unknown, input: unknown, path: string, present: boolean): string {
    if (!present) return literal(example)
    if (isObject(example) && isObject(input)) {
        return '{' + Object.entries(example).map(([key, value]) =>
            literal(key) + ':' + responseValue(value, input[key], childPath(path, key), Object.hasOwn(input, key)),
        ).join(',') + '}'
    }
    const lookup = '(jsonPath request.body ' + JSON.stringify(path) + ')'
    return '{{#if (eq ' + lookup + ' null)}}null{{else}}{{{toJson ' + lookup + '}}}{{/if}}'
}

function childPath(path: string, key: string) {
    return path + '[' + JSON.stringify(key) + ']'
}

export function statefulMappings(collection: string, request: string, response: string, id: string, selected: Operation[]) {
    if (!/^\/(?:[A-Za-z0-9_~.-]+\/)*[A-Za-z0-9_~.-]+$/.test(collection) ||
        collection.split('/').some(segment => segment === '.' || segment === '..')) {
        throw new Error('Enter a collection path such as /catalog/products.')
    }
    if (!selected.length) throw new Error('Select at least one operation.')
    const input = sample(request, 'Sample request')
    const output = sample(response, 'Sample response')
    if (!id || !Object.hasOwn(output, id)) throw new Error('Choose an identifier field from the sample response.')
    const context = 'resource:' + collection
    const quoted = JSON.stringify(context)
    const pathKey = '{{request.path.resourceId}}'
    const newKey = '{{request.id}}'
    const item = { urlPathTemplate: collection + '/{resourceId}' }
    const root = { urlPath: collection }
    const bodyPatterns = [{ equalToJson: '{}', ignoreExtraElements: true }]
    const exists = [{ key: pathKey, context, matcher: { not: { absent: true } } }]
    const object = (identity: string) => '{' + Object.entries(output).map(([key, value]) =>
        literal(key) + ':' + (key === id ? '{{{toJson ' + identity + '}}}' :
            responseValue(value, input[key], childPath('$', key), Object.hasOwn(input, key))),
    ).join(',') + '}'
    const get = (key: string) => '{{{state ' + key + ' context=' + quoted + '}}}'
    const json = { 'Content-Type': 'application/json' }
    const reply = (status: number, body: string) => ({ status, body, headers: json, transformers: ['response-template'] })
    const set = (key: string) => [{ operation: 'SET', context, key, value: object(key === newKey ? 'request.id' : 'request.path.resourceId') }]
    return selected.map(op => {
        const name = collection + ' · ' + operations[op]
        switch (op) {
        case 'create': return { name, request: { method: 'POST', ...root, bodyPatterns },
            response: reply(201, get('request.id')), metadata: { supermockStateOperations: set(newKey) } }
        case 'list': return { name, request: { method: 'GET', ...root },
            response: reply(200, "[{{{arrayJoin ',' (listState " + quoted + ')}}}]') }
        case 'read': return { name, request: { method: 'GET', ...item },
            response: reply(200, get('request.path.resourceId')), metadata: { supermockStateMatchers: exists } }
        case 'update': return { name, request: { method: 'PUT', ...item, bodyPatterns },
            response: reply(200, get('request.path.resourceId')),
            metadata: { supermockStateMatchers: exists, supermockStateOperations: set(pathKey) } }
        case 'remove': return { name, request: { method: 'DELETE', ...item }, response: { status: 204 },
            metadata: { supermockStateMatchers: exists, supermockStateOperations: [{ operation: 'DELETE', context, key: pathKey }] } }
        case 'clear': return { name, request: { method: 'DELETE', ...root }, response: { status: 204 },
            metadata: { supermockStateOperations: [{ operation: 'DELETE_CONTEXT', context }] } }
        case 'fallback': return { name, priority: 2147483647, request: { method: 'ANY',
            urlPathPattern: collection.replaceAll('.', '\\.') + '(/.*)?' },
            response: { status: 404, headers: json, body: '{"message":"Resource not found"}' } }
        }
    })
}
