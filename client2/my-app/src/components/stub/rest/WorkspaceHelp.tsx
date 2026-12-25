import { LuCircleHelp } from 'react-icons/lu'
import type { Topic } from '@/components/guides/catalog'
import './workspaceHelp.css'

const labels = {
  overview: 'Getting started', sandbox: 'Public sandboxes', login: 'Sign in', projects: 'Projects',
  project: 'Project overview', profile: 'My profile', settings: 'Project settings and access',
  security: 'Mock authentication and signing', stubs: 'Creating stubs', editor: 'Editing stubs',
  matching: 'Request conditions', data: 'Data sources', scenarios: 'Scenarios and state',
  variables: 'Dynamic state', response: 'Response templates', delay: 'Response delay',
  limits: 'Rate limits', webhooks: 'Webhooks', log: 'Request log', contract: 'OpenAPI documents',
  git: 'Git synchronization', chaos: 'Chaos testing', tools: 'Record and import', history: 'Version history',
  requester: 'Test request', recording: 'Traffic recording', mappings: 'WireMock mappings',
  portal: 'API portal', graphql: 'GraphQL', grpc: 'gRPC', api: 'API explorer', cli: 'Run via CLI',
  comparison: 'Comparison',
} satisfies Record<Topic, string>

export function pageTopic(path: string, hash = ''): Topic | undefined {
  const page = path.replace(/\/$/, '')
  if (!page) return 'overview'
  if (page === '/login') return 'login'
  if (page === '/dashboard') return 'profile'
  if (page === '/projects') return hash === 'data-sources' ? 'data' : 'projects'
  if (page.startsWith('/portal/')) return 'portal'
  if (/^\/project\/[^/]+$/.test(page)) return 'project'
  if (page.endsWith('/variables')) return 'variables'
  if (page.endsWith('/rest/stubs/create')) return 'stubs'
  if (page.endsWith('/rest/stubs')) {
    if (hash === 'graphql') return 'graphql'
    if (hash === 'request-log') return 'log'
    if (hash === 'manage') return 'tools'
    return 'stubs'
  }
  if (/\/rest\/stubs\/[^/]+$/.test(page)) return 'editor'
}

export type HelpTopic = Topic

export function Help({topic}: {topic: Topic}) {
  return <a className="workspace-help" aria-label={'Documentation for ' + labels[topic]}
    title={'Documentation · ' + labels[topic]} href={'/about/' + topic} target="_blank" rel="noopener noreferrer">
    <LuCircleHelp aria-hidden />
  </a>
}
