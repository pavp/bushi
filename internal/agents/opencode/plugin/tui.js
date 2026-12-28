// OpenCode shows the agent a message sent while it works before its next model call, so a running command holds it. This
// does then what Ctrl+B does: the command goes on in the background. Only a TUI plugin can; OpenCode gives the
// other kind no such method.

// lookEvery is how often a message that waits is looked at again, in milliseconds: a command may start after it was sent,
// and OpenCode moves none in the moment before it registers it.
const lookEvery = 500

const commands = new Set(['shell', 'execute'])

// makesCommit finds the git commands that make commits. Bushi checks a commit when its command ends, so one that
// ended in the background would go unchecked.
const makesCommit = /\bgit\b(?:'[^']*'|"[^"]*"|[^;&|'"])*\b(?:commit|merge(?!-)|rebase|cherry-pick|revert|am|pull)\b/

const textOf = (input) => Object.values(input ?? {}).filter((value) => typeof value === 'string').join('\n')

export default {
  id: 'bushi.tui',
  setup({ data, client }) {
    // The user's messages not delivered yet, by id.
    const pending = new Map()

    // holds says whether commands that may move are what keeps a message from sessionID's agent.
    const holds = (sessionID) => {
      const session = data.session.get(sessionID)
      if (!session || session.parentID) return false
      const step = data.session.message.list(sessionID).findLast(({ type }) => type === 'assistant')
      const running = (step?.content ?? []).filter(({ type, name, state }) => type === 'tool' && commands.has(name) && state.status === 'running')
      // OpenCode moves all of a session's commands or none.
      return running.length > 0 && !running.some(({ state }) => makesCommit.test(textOf(state.input)))
    }

    const look = () => {
      const waiting = [...pending.values()].filter(({ delivery }) => delivery === 'steer')
      for (const sessionID of new Set(waiting.map((message) => message.sessionID))) {
        try {
          if (holds(sessionID)) client.session.background({ sessionID }).catch(() => {})
        } catch {
          // The message waits for the command, as it does without Bushi.
        }
      }
    }

    const stop = data.listen(({ details: { type, data: event } }) => {
      if (type === 'session.inbox.enqueued') {
        const { item } = event
        // Another session's message carries its origin.
        if (item.type !== 'user' || item.payload?.metadata?.sessionOrigin) return
        pending.set(event.inboxID, { sessionID: event.sessionID, delivery: item.delivery })
      } else if (type === 'session.inbox.delivery.changed') {
        const message = pending.get(event.inboxID)
        if (!message) return
        message.delivery = event.delivery
      } else {
        if (type === 'session.inbox.delivered' || type === 'session.inbox.cancelled') pending.delete(event.inboxID)
        return
      }
      look()
    })
    const timer = setInterval(look, lookEvery)
    return () => {
      clearInterval(timer)
      stop()
    }
  },
}
