import { readFileSync } from 'node:fs'

const beside = (name) => readFileSync(new URL(name, import.meta.url), 'utf8')

const joined = (current, added) => (current ? current + '\n\n' + added : added)

// addInstructions reaches only the agents that lead a session: OpenCode gives an agent's instructions to no other.
function addInstructions(agents, text) {
  for (const id of ['build', 'plan']) {
    if (!agents.get(id)) continue
    agents.update(id, (agent) => {
      const current = agent.instructions
      // The object form is Plan mode's: selected holds while the agent is active, unselected is said when it is left.
      agent.instructions = typeof current === 'object' ? { ...current, selected: joined(current.selected, text) } : joined(current, text)
    })
  }
}

// addDocs leaves a server the user configured as it is; OpenCode reads their config before it runs plugins.
function addDocs(servers, docs) {
  if (servers.list().some(([name, server]) => name === docs.name || server.url === docs.url)) return
  // Without codemode: false OpenCode hides the tools the instructions name behind its execute tool.
  servers.set(docs.name, { type: 'remote', url: docs.url, oauth: false, codemode: false })
}

export default {
  id: 'bushi',
  setup: async (ctx) => {
    const instructions = beside('instructions.md')
    const { docs } = JSON.parse(beside('settings.json'))
    await ctx.agent.transform((agents) => addInstructions(agents, instructions))
    if (docs) await ctx.mcp.transform((servers) => addDocs(servers, docs))
  },
}
