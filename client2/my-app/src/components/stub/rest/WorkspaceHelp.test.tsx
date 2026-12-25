import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'
import { topics } from '@/components/guides/catalog'
import { Help, pageTopic } from './WorkspaceHelp'

afterEach(cleanup)

it('links each help button directly to its guide without replacing the current draft', () => {
  render(<>{topics.map(topic => <Help topic={topic} key={topic} />)}</>)
  const links = screen.getAllByRole('link', {name:/^Documentation for /}) as HTMLAnchorElement[]
  expect(links.map(link => link.pathname)).toEqual(topics.map(topic => '/about/' + topic))
  for (const link of links) {
    expect(link.target).toBe('_blank')
    expect(link.rel).toContain('noopener')
  }
})

it.each([
  ['/', 'overview'], ['/login', 'login'], ['/dashboard', 'profile'], ['/projects', 'projects'],
  ['/projects#data-sources', 'data'], ['/portal/2', 'portal'], ['/project/12', 'project'],
  ['/project/12/rest/stubs/', 'stubs'], ['/project/12/rest/stubs/create', 'stubs'],
  ['/project/12/rest/stubs/31', 'editor'], ['/project/12/variables', 'variables'],
  ['/project/12/rest/stubs#manage', 'tools'], ['/project/12/rest/stubs#request-log', 'log'],
  ['/project/12/rest/stubs#graphql', 'graphql'], ['/about/overview', undefined],
])('selects contextual help for %s', (url, topic) => {
  const [path, hash] = url!.split('#')
  expect(pageTopic(path, hash)).toBe(topic)
})
