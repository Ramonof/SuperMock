import { describe, expect, it } from 'vitest'
import { statefulMappings, type Operation } from './generateStatefulMappings'

const make = (path = '/items', input = '{}', output = '{"id":"example"}', id = 'id', choices: Operation[] = ['create']) =>
    statefulMappings(path, input, output, id, choices)

describe('stateful endpoint set', () => {
    it('rejects invalid paths, malformed examples and an absent identifier before generating mappings', () => {
        for (const path of ['items', '/', '/items/', '/x/../items', '/items?q=1', '/{group}']) {
            expect(() => make(path)).toThrow('collection path')
        }
        expect(() => make('/items', '[')).toThrow('valid JSON')
        expect(() => make('/items', '[]')).toThrow('JSON object')
        expect(() => make('/items', '{}', '{}')).toThrow('identifier field')
        expect(() => make('/items', '{}', '{"id":"1"}', 'id', [])).toThrow('Select at least one')
    })

    it('limits the fallback to the collection and its descendants and gives normal routes priority', () => {
        const [fallback] = make('/v1.2/items', '{}', '{"id":"1"}', 'id', ['fallback'])
        expect(fallback).toMatchObject({ priority: 2147483647, response: { status: 404 },
            request: { method: 'ANY', urlPathPattern: '/v1\\.2/items(/.*)?' } })
    })
})
