import { LuCircleHelp } from 'react-icons/lu'
import './workspaceHelp.css'

const guides = {
  matching: ['Request conditions', 'Choose a method and a path such as /orders/{id}. Match id as a path parameter. Add a header X-Mode equal to preview to restrict this stub to preview traffic. All conditions must pass. Lower priority numbers win, starting at 1.'],
  data: ['Data sources', 'Create a CSV source in Tools. Attach it to a stub and choose a lookup column and request value. Check that the source contains a matching row before testing the response.'],
  scenarios: ['Scenarios and state', 'Named scenarios start at Started. A match can move a scenario to another state for every caller of this project. For independent sessions, use dynamic state keyed by a user or order ID. Reset state clears project values and restarts scenarios.'],
  response: ['Response templates', 'Set the status and Content-Type header. Use direct JSON for fixed data. Enable templating to insert values such as {{request.path.id}} into the body. Test with /orders/42. A proxy forwards the request to an upstream service.'],
  delay: ['Response delay', 'Choose a fixed duration in milliseconds, a uniform range, or a log-normal distribution with a median and sigma. A stub can override the project delay. Check your client timeout before enabling long delays.'],
  limits: ['Rate limits', 'Define a named rate, time unit and burst capacity. Choose the default for the project or assign a rule to a stub. Send a burst of requests and check for HTTP 429.'],
  webhooks: ['Webhooks', 'Add a webhook to send a follow-up HTTP request when the stub matches. Use a test destination you control. Check the request log for delivery details.'],
  log: ['Request log', 'Filter by method, path or status. Open a request to inspect headers, captured body, matched stub and validation results. Review captured data before converting a request into a stub. Clearing the log removes recorded traffic for the project.'],
  contract: ['OpenAPI documents', 'Paste or upload an OpenAPI 3.0 or 3.1 document. Use soft validation to log warnings, hard validation to reject violations or hard-spec to use documented errors. Enable response validation to check both sides. Review generated stubs and remove sensitive examples before publishing documentation.'],
  git: ['Git synchronization', 'Provide the SSH repository, branch and file path. Save the settings and grant the deploy key access to the repository. Test the connection. Pull replaces the local contract and Push writes to Git. Save or discard drafts first. Synchronization is manual.'],
  settings: ['Project settings and access', 'Administrators can change the name, description and subdomain. Project roles govern who can edit the API. Mock authentication governs requests sent to the base URL. Test new credentials with a separate request before sharing access.'],
  chaos: ['Chaos testing', 'Choose the share of requests affected and at least one failure type. Socket close ends the connection, reset interrupts it, invalid HTTP sends a malformed response, and long delay simulates a slow service. Use 4xx or 5xx codes for HTTP failures. Save to apply to the entire project. Turn chaos off and save when finished.'],
  tools: ['Record and import', 'Use a test upstream when recording traffic. Review imported mappings, headers and credentials before replaying them. Export a copy before replacing mappings.'],
  history: ['Version history', 'Review saved project versions before restoring an earlier version. Save any open drafts first and refresh the editor after a restore.'],
} as const

export type HelpTopic = keyof typeof guides

export function Help({topic}: {topic: HelpTopic}) {
  return <a className="workspace-help" aria-label={'Documentation for ' + guides[topic][0]} title="Documentation"
    href={'/about/stubs#' + topic} target="_blank" rel="noopener noreferrer"><LuCircleHelp aria-hidden /></a>
}

export function WorkspaceGuide() {
  return <div className="workspace-guide">{Object.entries(guides).map(([key, [title, text]]) =>
    <section key={key} id={key}><h2>{title}</h2><p>{text}</p></section>)}</div>
}
