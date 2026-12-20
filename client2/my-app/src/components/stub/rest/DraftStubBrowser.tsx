import { useState } from 'react'
import { useShortcut } from '@/components/generic/Shortcuts'
import RestStubList, { type RestStub } from './RestStubList'

// Keep the create form mounted while browsing the log or existing stubs.
export default function DraftStubBrowser({ project }: { project: string }) {
  const [target, setTarget] = useState<'log' | 'stubs'>()
  const [stubs, setStubs] = useState<RestStub[]>([])
  useShortcut('R', 'Go to request log', () => setTarget('log'), !target)
  useShortcut('S', 'Go to REST stubs', () => setTarget('stubs'), !target)
  if (!target) return null
  return <section className="workspace-panel" aria-label="Project activity">
    <button type="button" onClick={() => setTarget(undefined)}>Close project activity</button>
    <RestStubList ProjectId={project} restStubs={stubs} setRestStubs={setStubs} initialTarget={target} />
  </section>
}
