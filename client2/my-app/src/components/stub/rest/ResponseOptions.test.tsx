import { useState } from 'react'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'
import ResponseOptions, { ResponseHeaderRows } from './ResponseOptions'

afterEach(cleanup)
function Form() {
  const [headers,setHeaders] = useState('{"content-type":"application/json","Set-Cookie":["a=b","c=d"]}')
  const [type,setType] = useState('json')
  const [fault,setFault] = useState('')
  return <>
    <ResponseOptions type={type} setType={setType} headers={headers} setHeaders={setHeaders} fault={fault} setFault={setFault} busy={false} />
    <ResponseHeaderRows value={headers} onChange={setHeaders} />
    <output>{JSON.stringify({headers:JSON.parse(headers),type,fault})}</output>
  </>
}
const read = () => JSON.parse(document.querySelector('output')!.textContent!)

it('retains repeated header values and updates the existing MIME header without changing its case', () => {
  render(<Form />)
  fireEvent.change(screen.getByLabelText('Content type'), {target:{value:'application/xml'}})
  fireEvent.change(screen.getByLabelText('Response header 2 value 1'), {target:{value:'abc=123'}})
  expect(read()).toEqual({type:'text',fault:'',headers:{'content-type':'application/xml','Set-Cookie':['abc=123','c=d']}})
  fireEvent.click(screen.getByLabelText('Remove Response header 2 value 1'))
  expect(read().headers['Set-Cookie']).toEqual(['c=d'])
})

it('switches between direct, fault and proxy without losing a template', () => {
  render(<Form />)
  fireEvent.click(screen.getByLabelText('Enable dynamic response templating'))
  expect(read().type).toBe('template')
  fireEvent.click(screen.getByText('Fault'))
  expect(read().fault).toBe('EMPTY_RESPONSE')
  fireEvent.change(screen.getByLabelText('Network fault'),{target:{value:'CONNECTION_RESET_BY_PEER'}})
  expect(read().fault).toBe('CONNECTION_RESET_BY_PEER')
  fireEvent.click(screen.getByText('Proxy'))
  expect(read()).toMatchObject({type:'proxy',fault:''})
  fireEvent.click(screen.getByText('Direct'))
  expect(read()).toMatchObject({type:'template',fault:''})
})
