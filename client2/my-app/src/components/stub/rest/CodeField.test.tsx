import { useState } from 'react'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { CodeField, RequestConditions } from './CodeField'
import { beautify, highlights } from './stubCode'

afterEach(cleanup)

it('only changes JSON whitespace, preserving unsafe integers, escapes, empty arrays and duplicate keys', () => {
  const raw = '{"id":90071992547409931234,"id":1.20e-3,"q":"a\\\"b\\u0020, {}","items":[{},[],false,null]}'
  const pretty = beautify(raw)
  expect(pretty).toBe('{\n  "id": 90071992547409931234,\n  "id": 1.20e-3,\n  "q": "a\\\"b\\u0020, {}",\n  "items": [\n    {},\n    [],\n    false,\n    null\n  ]\n}')
  expect(beautify(pretty)).toBe(pretty)
})

it('keeps literal, quoted and unquoted template sections intact', () => {
  const status = "{{#if (state request.path.id context='demo.orders')}}confirmed{{else}}pending{{/if}}"
  const template = '{"status":"' + status + '","items":{{{data.items}}}}'
  expect(beautify(template,true)).toBe('{\n  "status": "' + status + '",\n  "items": {{{data.items}}}\n}')
  const spans = highlights(template)
  expect(spans.filter(s => s.kind === 'template').map(s => template.slice(s.from,s.to))).toEqual([
    "{{#if (state request.path.id context='demo.orders')}}", '{{else}}','{{/if}}','{{{data.items}}}',
  ])
  expect(spans.every((s,i) => !i || spans[i-1].to <= s.from)).toBe(true)
  expect(() => beautify(template)).toThrow()
})

it('formats spaces in a standalone matcher without changing its quoted argument', () => {
  expect(beautify("{{eq   request.path    'two  words'}}", true)).toBe("{{eq request.path 'two  words'}}")
})

it('keeps draft JSON and expands the conditions editor without submitting', () => {
  const submit = vi.fn()
  function Form() {
    const [text, setText] = useState('{"headers":{"X-Mode":{"equalTo":"demo"}}}')
    return <form onSubmit={submit}><RequestConditions value={text} onChange={setText} /></form>
  }
  const {container} = render(<Form />)
  const details = container.querySelector('details')!
  expect(details.open).toBe(false)
  fireEvent.click(container.querySelector('summary')!)
  const input = screen.getByLabelText('Request conditions JSON') as HTMLTextAreaElement
  const button = screen.getByRole('button',{name:'Beautify'})
  fireEvent.click(button)
  expect(input.value).toContain('\n    "X-Mode": {')
  expect(container.querySelector('.syntax-key')?.textContent).toBe('"headers"')
  fireEvent.change(input,{target:{value:'{"bad":'}})
  fireEvent.click(button)
  expect(screen.getByRole('alert').textContent).toContain('Invalid JSON')
  expect(input.value).toBe('{"bad":')
  expect(submit).not.toHaveBeenCalled()
})

it('leaves plain text unchanged and never renders markup from the draft', () => {
  const onChange = vi.fn()
  const {container} = render(<CodeField templates label="Response body" value="<b>{{request.path}}</b>" onChange={onChange} />)
  fireEvent.click(screen.getByText('Beautify'))
  expect(onChange).not.toHaveBeenCalled()
  expect(container.querySelector('b')).toBeNull()
  expect(container.querySelector('.syntax-template')?.textContent).toBe('{{request.path}}')
})
