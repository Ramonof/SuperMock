// ANY is a matcher only. The requester sends a concrete method via the management API.
export const requestMethods = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS', 'TRACE', 'QUERY']
export const stubMethods = [...requestMethods, 'ANY']
