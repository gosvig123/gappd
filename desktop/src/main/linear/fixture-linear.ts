/** A fictional Linear for fixture sessions: sign-in ends at once and nothing leaves this Mac. */
export function fixtureLinear() {
  const issues = new Map<string, { id: string; identifier: string; title: string; url: string; state: { name: string } }>()
  const page = (nodes: unknown[]) => ({ nodes, pageInfo: { hasNextPage: false, endCursor: null } })
  const answer = (query: string, variables: { ids?: string[]; input?: { id: string; title: string } }) => {
    if (query.includes('viewer')) return { viewer: { id: 'user-you' }, organization: { name: 'Example Workspace' } }
    if (query.includes('teams(')) return { teams: page([{ id: 'team-eng', name: 'Engineering' }, { id: 'team-ops', name: 'Operations' }]) }
    if (query.includes('users(')) return { users: page([{ id: 'user-you', name: 'You Example', email: 'you@example.test' }, { id: 'user-jordan', name: 'Jordan Patel', email: 'jordan.patel@example.test' }]) }
    if (query.includes('issues(')) return { issues: { nodes: (variables.ids ?? []).flatMap((id) => issues.get(id) ?? []) } }
    const { id, title } = variables.input!
    // This title shows how one failed issue looks.
    if (title === 'Fail') return null
    const identifier = `EX-${issues.size + 1}`
    const issue = { id, identifier, title, url: `https://linear.app/example/issue/${identifier}`, state: { name: 'Todo' } }
    issues.set(id, issue)
    return { issueCreate: { success: true, issue } }
  }
  return {
    clientId: 'fixture',
    openExternal: async (url: string) => {
      const sent = new URL(url)
      const redirect = sent.searchParams.get('redirect_uri')
      if (redirect) await fetch(`${redirect}?code=fixture&state=${sent.searchParams.get('state')}`)
    },
    fetcher: (async (url: string, init: RequestInit) => {
      if (url.endsWith('/oauth/token')) return Response.json({ access_token: 'fixture', refresh_token: 'fixture', expires_in: 86_400 })
      if (url.endsWith('/oauth/revoke')) return Response.json({})
      const { query, variables } = JSON.parse(String(init.body))
      const data = answer(query, variables)
      return data ? Response.json({ data }) : Response.json({ errors: [{ message: 'The fixture refused this issue.' }] })
    }) as typeof fetch,
  }
}
