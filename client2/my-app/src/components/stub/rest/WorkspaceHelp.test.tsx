import { render, screen } from '@testing-library/react'
import { expect, it } from 'vitest'
import { Help, WorkspaceGuide, type HelpTopic } from './WorkspaceHelp'

it('opens each workspace topic in a separate tab at a populated guide section', () => {
  const topics: HelpTopic[] = ['matching','data','scenarios','response','delay','limits','webhooks','log','contract','git','settings','chaos','tools','history']
  render(<><WorkspaceGuide />{topics.map(topic => <Help topic={topic} key={topic} />)}</>)
  for (const link of screen.getAllByRole('link') as HTMLAnchorElement[]) {
    expect(link.pathname).toBe('/about/stubs')
    expect(link.target).toBe('_blank')
    const section = document.querySelector(link.hash)!
    expect(section.querySelector('p')!.textContent!.length).toBeGreaterThan(80)
    expect(link.getAttribute('aria-label')).toContain(section.querySelector('h2')!.textContent)
  }
})
