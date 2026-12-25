import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'
import OrderPreview from './OrderPreview'

afterEach(cleanup)

it('allows independent changes to the same order in QA and CI', () => {
  render(<OrderPreview />)
  const qa = within(screen.getByRole('region', {name: 'QA'}))
  const ci = within(screen.getByRole('region', {name: 'CI'}))
  const states = () => [qa, ci].map(session => session.getByRole('status').textContent)
  expect(states()).toEqual(['pending', 'confirmed'])
  fireEvent.click(qa.getByRole('button'))
  expect(states()).toEqual(['confirmed', 'confirmed'])
  fireEvent.click(ci.getByRole('button'))
  expect(states()).toEqual(['confirmed', 'pending'])
  fireEvent.click(qa.getByRole('button'))
  expect(states()).toEqual(['pending', 'pending'])
})
