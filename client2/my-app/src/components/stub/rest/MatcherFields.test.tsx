import { useState } from 'react'
import { cleanup, render, screen, fireEvent } from '@testing-library/react'
import { afterEach, it, expect } from 'vitest'
import MatcherFields from './MatcherFields'

afterEach(cleanup)
function Form({initial = '{}', template = true}) {
  const [value, set] = useState(initial)
  return <form><MatcherFields value={value} onChange={set} template={template} /><output>{value}</output></form>
}
function change(label:string,value:string) {
  fireEvent.change(screen.getByLabelText(label), {target:{value}})
}
function read() { return JSON.parse(document.querySelector('output')!.textContent!) }

it('combines negated query and body matchers while preserving advanced rules', () => {
  const original = {metadata:{keep:true},headers:{Test:{or:[{equalTo:'a'},{equalTo:'b'}]}}}
  render(<Form initial={JSON.stringify(original)} />)
  fireEvent.click(screen.getByText('Query param'))
  change('Query param 1 name','mode')
  change('Query param 1 value','private')
  fireEvent.click(screen.getByLabelText('Negate Query param 1'))
  fireEvent.click(screen.getByText('Body'))
  change('Body 1 operator','equalToJson')
  change('Body 1 value','{"id":1}')
  expect(read()).toEqual({...original,queryParameters:{mode:{not:{equalTo:'private'}}},bodyPatterns:[{equalToJson:'{"id":1}'}]})
  fireEvent.click(screen.getByLabelText('Remove Body 1'))
  fireEvent.click(screen.getByLabelText('Remove Query param 1'))
  expect(read()).toEqual(original)
})

it('guards template mode and duplicate header names and retains both predicates', () => {
  render(<Form template={false} initial='{"headers":{"X-Test":{"absent":true}}}' />)
  expect((screen.getByText('Path parameter') as HTMLButtonElement).disabled).toBe(true)
  fireEvent.click(screen.getByRole('button',{name:'Header'}))
  change('Header 2 name','x-test')
  expect(document.querySelector('form')!.checkValidity()).toBe(false)
  change('Header 2 name','X-Region')
  expect(document.querySelector('form')!.checkValidity()).toBe(true)
  expect(read().headers).toEqual({'X-Test':{absent:true},'X-Region':{equalTo:''}})
})

it('keeps malformed drafts intact and adds or removes scenario transitions', () => {
  const {unmount} = render(<Form initial="{" />)
  expect(screen.queryByText('Header')).toBeNull()
  unmount()
  render(<Form />)
  change('Scenario name','Basket')
  change('Required state','Started')
  change('Next state','Full')
  expect(read().scenario).toEqual({name:'Basket',requiredState:'Started',newState:'Full'})
  fireEvent.click(screen.getByText('Remove scenario'))
  expect(read()).toEqual({})
})
