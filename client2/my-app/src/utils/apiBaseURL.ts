export function apiBaseURL(configured: string | undefined, pageURL: string): string {
  const url = new URL(pageURL)
  if (configured?.trim()) {
    return new URL(configured.trim(), url.origin).href.replace(/\/+$/, '')
  }
  url.port = '8080'
  return new URL('/api/v1', url.origin).href
}
