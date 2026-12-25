import { Help } from './WorkspaceHelp'
import { useRef } from 'react'
import { useShortcut } from '@/components/generic/Shortcuts'

export default function StubSectionHeading({ section }: { section: 'Request' | 'Response' }) {
  const heading = useRef<HTMLHeadingElement>(null)
  const key = section === 'Request' ? 'O' : 'P'
  useShortcut(key, 'Go to ' + section.toLowerCase() + ' section', () => {
    heading.current?.focus({ preventScroll: true })
    heading.current?.scrollIntoView({ block: 'start' })
  })
  return <h3 aria-label={section} ref={heading} tabIndex={-1} aria-keyshortcuts={'Shift+' + key}
    style={{ fontWeight: 700, scrollMarginTop: '6rem' }}>{section} <Help topic={section === 'Request' ? 'matching' : 'response'} /></h3>
}
