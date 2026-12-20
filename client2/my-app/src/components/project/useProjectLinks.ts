import { useNavigate } from '@tanstack/react-router'
import { useShortcut } from '@/components/generic/Shortcuts'

// When the stub list is already mounted it handles these locally instead.
export function useProjectLinks(projectId: string, enabled = true) {
  const navigate = useNavigate()
  useShortcut('S', 'Go to REST stubs', () => {
    void navigate({ to: '/project/$projectId/rest/stubs', params: { projectId } })
  }, enabled)
  useShortcut('R', 'Go to request log', () => {
    void navigate({ to: '/project/$projectId/rest/stubs', params: { projectId }, hash: 'request-log' })
  }, enabled)
}
