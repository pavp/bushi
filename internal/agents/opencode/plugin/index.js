import { execFile } from 'node:child_process'
import { createHash } from 'node:crypto'
import { mkdirSync, readFileSync, renameSync, rmSync, writeFileSync } from 'node:fs'
import path from 'node:path'

const beside = (name) => readFileSync(new URL(name, import.meta.url), 'utf8')

// source is read with the module, so it is the code that runs even if an upgrade replaces the file later.
const source = beside('index.js')

const joined = (current, added) => (current ? current + '\n\n' + added : added)

// addInstructions reaches only the agents that lead a session: OpenCode gives an agent's instructions to no other.
// It marks their descriptions too, which OpenCode's agent list shows, first since it cuts
// long ones, so the user sees that Bushi is on.
function addInstructions(agents, text) {
  for (const id of ['build', 'plan']) {
    if (!agents.get(id)) continue
    agents.update(id, (agent) => {
      const current = agent.instructions
      // The object form is Plan mode's: selected holds while the agent is active, unselected is said when it is left.
      agent.instructions = typeof current === 'object' ? { ...current, selected: joined(current.selected, text) } : joined(current, text)
      agent.description = ['(with Bushi)', agent.description].filter(Boolean).join(' ')
    })
  }
}

// setGeneral gives OpenCode's own general agent the model chosen in Bushi. One the user's config names stays: OpenCode
// reads it before it runs plugins.
function setGeneral(agents, model) {
  if (agents.get('general')) agents.update('general', (agent) => { agent.model ??= model })
}

// addDocs leaves a server the user configured as it is; OpenCode reads their config before it runs plugins.
function addDocs(servers, docs) {
  if (servers.list().some(([name, server]) => name === docs.name || server.url === docs.url)) return
  // Without codemode: false OpenCode hides the tools the instructions name behind its execute tool.
  servers.set(docs.name, { type: 'remote', url: docs.url, oauth: false, codemode: false })
}

// addEngram registers the server Engram's own setup named, unless the user did. Its tools need codemode: false for the
// reason above, also on the user's server when they chose neither.
function addEngram(servers, configDir) {
  const own = servers.list().find(([name]) => name === 'engram')?.[1]
  if (own) return servers.set('engram', { ...own, codemode: own.codemode ?? false })
  let command
  try {
    command = JSON.parse(readFileSync(path.join(configDir, 'bushi', 'engram-server.json'), 'utf8')).mcp.engram.command
  } catch {
    // Without Engram the session works, only without memory; doctor says why.
  }
  if (command) servers.set('engram', { type: 'local', command, codemode: false })
}

// answerTimeout bounds how long a bushi that hangs holds a command, in milliseconds.
const answerTimeout = 5000

// guards are the tools whose calls bushi judges before they run, with the hook that judges each.
const guards = new Map([['shell', 'pre-tool-use-bash'], ['read', 'pre-tool-use-read'], ['grep', 'pre-tool-use-read'], ['glob', 'pre-tool-use-read'], ['edit', 'pre-tool-use-edit'], ['write', 'pre-tool-use-edit'], ['patch', 'pre-tool-use-edit'], ['subagent', 'pre-tool-use-agent']])

// reports are the tools whose finished calls bushi looks at, with the hook that does.
const reports = new Map([['shell', 'post-tool-use-bash'], ['edit', 'post-tool-use'], ['write', 'post-tool-use'], ['patch', 'post-tool-use']])

const searches = new Set(['grep', 'glob'])

// foundFile is the file a match of grep or an entry of glob names, relative to directory in the tool's output.
const foundFile = (directory, found) => path.resolve(directory, (found.entry ?? found).path)

// moreMatches is OpenCode's note on a line it cut around the first of several matches, at its own sizes.
const moreMatches = ({ text, submatches }) =>
  submatches?.length > 1 && text.length > 2000 ? ` (${submatches.length < 100 ? submatches.length : submatches.length + '+'} matches, showing the first)` : ''

// withoutFiles is a search's result without the files in omit, its text written again as OpenCode writes it and never
// longer than it was, since OpenCode cuts it at a size the plugin does not see.
function withoutFiles(result, directory, omit) {
  const output = result.output.filter((found) => !omit.includes(foundFile(directory, found)))
  const lines = output[0]?.entry ? [`Found ${output.length} matches`] : []
  let room = result.content.reduce((total, { text = '' }) => total + text.length, 0)
  let truncated = result.metadata?.truncated
  let shown = 0
  let current
  for (const found of output) {
    const file = foundFile(directory, found)
    const next = found.entry ? [`  Line ${found.line}${moreMatches(found)}: ${found.text}`] : [file]
    if (found.entry && file !== current) next.unshift(...(current ? [''] : []), file + ':')
    room -= next.join('\n').length + 1
    if (room < 0) {
      truncated = true
      break
    }
    lines.push(...next)
    current = file
    shown++
  }
  if (!output.length) lines.push('No other results')
  if (truncated) lines.push('', `(Results are truncated: showing first ${shown} results. Consider using a more specific path or pattern.)`)
  return { ...result, output, content: [{ type: 'text', text: lines.join('\n') }] }
}

const join = (...texts) => texts.filter(Boolean).join('\n\n')

// ask resolves to the answer of bushi's hook about one call, or to nothing when it gave none.
async function ask(bin, hook, call) {
  const args = ['hook', '--runtime', 'opencode', hook]
  try {
    // execFile reports a missing bushi to its callback, but throws at once for one the system cannot start.
    const out = await new Promise((resolve, reject) => {
      const child = execFile(bin, args, { timeout: answerTimeout, killSignal: 'SIGKILL', maxBuffer: Infinity }, (error, stdout) => (error ? reject(error) : resolve(stdout)))
      // A bushi that ends before it reads its input breaks the pipe; the callback above already covers it.
      child.stdin?.on('error', () => {})
      child.stdin?.end(JSON.stringify(call))
    })
    return JSON.parse(out)
  } catch {
    return undefined
  }
}

// parentOf is the session that launched sessionID; without an answer the call is judged as a main session's.
async function parentOf(ctx, sessionID) {
  try {
    return (await ctx.session.get({ sessionID }))?.parentID
  } catch {
    return undefined
  }
}

// agentOf is the agent a child session runs as now; a launch that continues it may name another, which it then becomes.
async function agentOf(ctx, sessionID) {
  try {
    return (await ctx.session.get({ sessionID }))?.agent
  } catch {
    return undefined
  }
}

async function guardCalls(ctx, { bin, configDir }) {
  const notices = new Map()
  const warned = new Set()
  // With resume false the message waits for the session's next step instead of starting one.
  const tell = (sessionID, description, text) => ctx.session.synthetic({ sessionID, description, text, resume: false }).catch(() => {})

  // judge resolves to the answer of bushi's hook about event's call, empty when it gave none.
  const judge = async (hook, { tool, sessionID, agent, id: callID, input }) => {
    const parentID = await parentOf(ctx, sessionID)
    const childAgent = tool === 'subagent' && input.sessionID ? await agentOf(ctx, input.sessionID) : undefined
    const answer = await ask(bin, hook, { configDir, sessionID, parentID, agent, callID, cwd: ctx.location.directory, tool, input, childAgent })
    if (answer) return answer
    if (!warned.has(sessionID)) {
      warned.add(sessionID)
      await tell(sessionID, 'Bushi did not check a call', 'Bushi did not check a shell command, a read, a search, a file edit or a subagent launch, so it ran without all of its guards, and later ones may too. Tell the user, and ask them to run bushi doctor --runtime opencode.')
    }
    return {}
  }

  await ctx.tool.hook('execute.before', async (event) => {
    const hook = guards.get(event.tool)
    if (!hook) return
    const answer = await judge(hook, event)
    if (answer.deny) throw new Error(answer.reason)
    const notice = join(answer.notice, answer.context)
    if (notice) notices.set(event.id, notice)
  })

  await ctx.tool.hook('execute.after', async (event) => {
    const completed = event.status === 'completed'
    const hook = completed && reports.get(event.tool)
    let found = hook ? await judge(hook, event) : {}
    if (completed && searches.has(event.tool) && event.result.output?.length) {
      const directory = ctx.location.directory
      const paths = [...new Set(event.result.output.map((o) => foundFile(directory, o)))]
      found = await judge('post-tool-use-search', { ...event, input: { paths } })
      if (found.omit) event.result = withoutFiles(event.result, directory, found.omit)
    }
    const notice = join(notices.get(event.id), found.notice, found.context)
    notices.delete(event.id)
    if (!notice) return
    // Code Mode reads a call's output and not its content, and a failed call has neither.
    if (!completed || event.codemode) return tell(event.sessionID, 'Bushi has a notice', notice)
    event.result = { ...event.result, content: [...event.result.content, { type: 'text', text: notice }] }
  })
}

// atWork says whether a verifier was started and its report not read yet, so that a message joins that run: the start
// recorded for it says which commit it checks. waiting holds those that rest only until their own work ends.
function atWork(history, waiting) {
  const last = history.findLast(({ type }) => ['user', 'assistant', 'idle'].includes(type))
  return last && (last.type !== 'idle' || (last.outcome === 'succeeded' && waiting))
}

// relayPrompts gives bushi what the user types in a main session, which answers a plan that waits, and what a writer or
// a verifier is asked, which names the paths one may edit and starts the other; it takes a session out of sentBack at each prompt. An error in the hook would make OpenCode drop the prompt, so none may leave it.
async function relayPrompts(ctx, { bin, configDir }, sentBack, waiting) {
  const warned = new Set()
  await ctx.session.hook('prompt', async ({ sessionID, prompt, metadata }) => {
    try {
      // Another session's message carries its origin; a session that cannot be looked up may be a subagent's.
      sentBack.delete(sessionID)
      if (metadata?.sessionOrigin) return
      const session = await ctx.session.get({ sessionID })
      if (!session) return
      const { parentID, agent } = session
      if (parentID && !['bushi-writer', 'bushi-verifier'].includes(agent)) return
      if (parentID && agent === 'bushi-verifier' && atWork(await ctx.session.context({ sessionID }), waiting.has(sessionID))) return
      const event = { configDir, sessionID, cwd: ctx.location.directory, prompt: prompt.text }
      if (await (parentID ? ask(bin, 'subagent-start', { ...event, parentID, agent }) : ask(bin, 'user-prompt-submit', event))) return
      // A parent is told once for all its subagents.
      const about = parentID ? 'subagents of ' + parentID : sessionID
      if (warned.has(about)) return
      warned.add(about)
      const missed = parentID
        ? 'Bushi did not see what a subagent was asked, so a writer may edit outside its paths and a verdict may not count: check them yourself.'
        : "Bushi did not see the user's message, so a plan that waits for their reply still waits."
      // Not awaited: OpenCode may hold the session until this hook returns.
      ctx.session.synthetic({
        sessionID: parentID ?? sessionID,
        description: 'Bushi did not see a message',
        text: missed + ' Tell the user, and ask them to run bushi doctor --runtime opencode.',
        resume: false,
      }).catch(() => {})
    } catch {
      // The prompt matters more than what bushi would have made of it.
    }
  })
}

// lastCompaction is the id of the compaction history starts from, which OpenCode loads no message before.
const lastCompaction = ([first]) => (first?.type === 'compaction' && first.status === 'completed' ? first.id : undefined)

// contextUse is the size of the last prompt in history and the largest one its model takes, zero when OpenCode does not
// know; nothing before the first reply.
async function contextUse(ctx, history) {
  const last = history.findLast(({ type, tokens }) => type === 'assistant' && tokens)
  if (!last) return undefined
  const { data } = await ctx.model.list()
  const { input, context = 0 } = data.find(({ providerID, id }) => providerID === last.model.providerID && id === last.model.id)?.limit ?? {}
  return { tokens: last.tokens.input + last.tokens.cache.read + last.tokens.cache.write, limit: input && context ? Math.min(input, context) : input || context }
}

const lengthOf = (content = []) => content.reduce((total, { text = '' }) => total + text.length, 0)

// lengthAfter is how many characters of history came after its last reading, which holds that reply but not its results.
function lengthAfter(history) {
  const at = history.findLastIndex(({ type, tokens }) => type === 'assistant' && tokens)
  const results = (history[at].content ?? []).filter(({ type }) => type === 'tool').map(({ state }) => lengthOf(state.content))
  return [...results, ...history.slice(at + 1).map(({ text = '', content, output }) => text.length + lengthOf(content) + (output?.output ?? '').length)].reduce((a, b) => a + b, 0)
}

// contextCounter resolves to what bushi says is left of a session's context, or to nothing until 5% more of it is used:
// a message costs some models about 100 tokens in OpenCode. It is no part of a call's result because agents took it
// there for text of the file they read.
function contextCounter(ctx, { bin, configDir }) {
  // The use each session was last told at.
  const told = new Map()
  return async (sessionID, history, usage) => {
    if (!usage.limit) return undefined
    const last = told.get(sessionID)
    if (last !== undefined && usage.tokens >= last && usage.tokens - last < usage.limit * 0.05) return undefined
    told.set(sessionID, usage.tokens)
    const { parentID, agent } = await ctx.session.get({ sessionID })
    const { output, reasoning } = history.findLast(({ type, tokens }) => type === 'assistant' && tokens).tokens
    // Bushi takes an event without an agent for the main session's.
    const event = { configDir, sessionID, parentID, agent: agent ?? (parentID && 'subagent'), cwd: ctx.location.directory }
    return (await ask(bin, 'context-left', { ...event, usage: { ...usage, tokens: usage.tokens + output + reasoning }, added: lengthAfter(history) }))?.context
  }
}

// watchSteps adds to a main session's steps what bushi says of its task, on the first one this server runs and on the
// one after each compaction, and of how full its context is. Unless the context counter is off, every session's steps
// carry what is left. An error in the hook would fail the step, so none may leave it.
async function watchSteps(ctx, { bin, configDir }) {
  // The compaction each main session was last announced after.
  const announced = new Map()
  const children = new Set()
  const warned = new Set()
  const contextLeft = process.env.BUSHI_CONTEXT_COUNTER !== '0' ? contextCounter(ctx, { bin, configDir }) : undefined
  await ctx.session.hook('experimental.step', async ({ sessionID, messages }) => {
    // put adds bushi's answer to the step and resolves to whether it gave one, which the session is told of once.
    const put = async (hook, event, missed) => {
      const answer = await ask(bin, hook, { configDir, sessionID, cwd: ctx.location.directory, ...event })
      const { context, notice } = answer ?? {}
      // The user sees a message's description, never its text.
      if (context) messages.push(notice === context ? { text: context, description: notice } : { text: context })
      if (notice && notice !== context) messages.push({ text: notice, description: notice })
      if (!answer && !warned.has(sessionID)) {
        warned.add(sessionID)
        messages.push({ description: missed.split('. ')[0], text: missed + ' Tell the user, and ask them to run bushi doctor --runtime opencode.' })
      }
      return answer
    }
    try {
      const count = async (history, usage) => {
        const text = contextLeft && usage && (await contextLeft(sessionID, history, usage))
        if (text) messages.push({ text })
      }
      if (!announced.has(sessionID) && !children.has(sessionID)) {
        const session = await ctx.session.get({ sessionID })
        if (!session) return
        if (session.parentID) children.add(sessionID)
      }
      if (children.has(sessionID)) {
        if (!contextLeft) return
        const history = await ctx.session.context({ sessionID })
        return await count(history, await contextUse(ctx, history))
      }
      const history = await ctx.session.context({ sessionID })
      const compaction = lastCompaction(history)
      if (!announced.has(sessionID) || announced.get(sessionID) !== compaction) {
        // The prompt this step answers is not in the history yet, so a new session's is empty.
        const source = announced.has(sessionID) ? 'compact' : history.length ? 'resume' : 'startup'
        announced.set(sessionID, compaction)
        if (!(await put('session-start', { source }, 'Bushi did not look for a task document. Look in .bushi/tasks yourself for one of this branch.'))) return
      }
      const usage = await contextUse(ctx, history)
      const zone = usage && await put('post-tool-batch', { usage }, 'Bushi did not read how full the context is. No notice will come before it is compacted, so keep the task document up to date.')
      if (!zone?.context) await count(history, usage)
    } catch {
      // The step matters more than what bushi would have added to it.
    }
  })
}

// without removes text from every string inside value.
function without(value, text) {
  for (const [key, item] of Object.entries(value)) {
    if (typeof item === 'string') value[key] = item.replace(text, () => '')
    else if (item && typeof item === 'object') without(item, text)
  }
}

const readingTools = ['read', 'glob', 'grep', 'shell']
const reviewTools = new Map([['bushi-reviewer', new Set([...readingTools, 'subagent'])], ['bushi-review-lens', new Set(readingTools)]])
const reviewerSkips = new Set(['core/instructions', 'core/mcp-guidance'])

// leanReviewer leaves the requests of a review's agents with the tools they use and without the project's instructions and the
// guidance on servers it cannot call. Some providers send a copy of the text in options instead of system, so it goes
// from both. An error in the hook would fail the request, so none may leave it.
async function leanReviewer(ctx) {
  let warned = false
  await ctx.session.hook('context', ({ agent, tools, system, options }) => {
    const uses = reviewTools.get(agent)
    if (!uses) return
    try {
      for (const name of Object.keys(tools)) if (!uses.has(name)) delete tools[name]
      const sources = system.flatMap((part) => part.metadata?.experimental?.instructions ?? [])
      if (!sources.length && !warned) {
        warned = true
        console.error(`bushi: OpenCode does not list where its instructions come from, so ${agent} runs with the project's instructions`)
      }
      for (const { key, text } of sources) {
        if (!text || !reviewerSkips.has(key)) continue
        for (const part of system) if (part.text) part.text = part.text.replace(text, () => '')
        if (options) without(options, text)
      }
    } catch (error) {
      console.error('bushi:', error)
    }
  })
}

// keepTasks asks a summary to keep the session's task. OpenCode also writes summaries ahead of time, so this hook does
// not mean that the session is compacted now.
async function keepTasks(ctx, { bin, configDir }) {
  const warned = new Set()
  await ctx.session.hook('compaction', async ({ sessionID, system }) => {
    try {
      const session = await ctx.session.get({ sessionID })
      if (!session || session.parentID) return
      const answer = await ask(bin, 'pre-compact', { configDir, sessionID, cwd: ctx.location.directory })
      if (answer?.text) system.push({ type: 'text', text: answer.text })
      if (answer || warned.has(sessionID)) return
      warned.add(sessionID)
      // Not awaited: OpenCode may hold the session until this hook returns.
      ctx.session.synthetic({
        sessionID,
        description: 'Bushi did not see a summary',
        text: "Bushi did not name the task a summary of this session keeps: read the branch's task document in .bushi/tasks, if there is one, before going on. Tell the user, and ask them to run bushi doctor --runtime opencode.",
        resume: false,
      }).catch(() => {})
    } catch {
      // The summary matters more than what bushi would have added to it.
    }
  })
}

// lastReply is the text of the last reply in history.
const lastReply = (history) =>
  (history.findLast(({ type }) => type === 'assistant')?.content ?? []).filter(({ type }) => type === 'text').map(({ text }) => text).join('\n')

// noticeDelay is how long after the end of a turn its notice for the user comes, in milliseconds: a message sent while
// the hook runs, even with resume false, makes OpenCode start another turn.
const noticeDelay = 500

// checkTurns lets bushi send a main session back once when its turn ends with something missing, and gives it the
// report a verifier ends with. An error in the hook would fail the turn, so none may leave it.
async function checkTurns(ctx, { bin, configDir }, sentBack, waiting) {
  const warned = new Set()
  await ctx.session.hook('experimental.idle', async ({ sessionID, background }) => {
    const later = (message) => setTimeout(async () => {
      try {
        await ctx.session.synthetic({ sessionID, ...message, resume: false })
      } catch {
        // The session is gone, and its notice with it.
      }
    }, noticeDelay)
    try {
      const session = await ctx.session.get({ sessionID })
      if (!session) return
      const { parentID, agent } = session
      if (parentID) {
        // The hook runs again when the verifier's own work ends, and its report comes then.
        if (agent !== 'bushi-verifier') return
        if (background.some((work) => work.sessionID === sessionID)) return void waiting.add(sessionID)
        waiting.delete(sessionID)
        const lastMessage = lastReply(await ctx.session.context({ sessionID }))
        if (await ask(bin, 'subagent-stop', { configDir, sessionID, parentID, agent, cwd: ctx.location.directory, lastMessage })) return
        const about = 'subagents of ' + parentID
        if (warned.has(about)) return
        warned.add(about)
        // Not awaited: OpenCode holds the verifier until this hook returns.
        ctx.session.synthetic({
          sessionID: parentID,
          description: 'Bushi did not record a verdict',
          text: "Bushi did not record a verifier's verdict, so the work it checked still counts as unverified. Tell the user, and ask them to run bushi doctor --runtime opencode.",
          resume: false,
        }).catch(() => {})
        return
      }
      // The hook runs again when the session's own subagent ends, with the work complete.
      if (background.some((work) => work.kind === 'subagent' && work.sessionID === sessionID)) return
      const commandRunning = background.some((work) => work.kind === 'shell' && work.sessionID === sessionID) || undefined
      const history = await ctx.session.context({ sessionID })
      const lastMessage = lastReply(history)
      const stopActive = sentBack.delete(sessionID)
      const usage = await contextUse(ctx, history)
      const answer = await ask(bin, 'stop', { configDir, sessionID, cwd: ctx.location.directory, lastMessage, stopActive, commandRunning, usage })
      if (answer?.block && !stopActive) {
        sentBack.add(sessionID)
        if (answer.notice) await ctx.session.synthetic({ sessionID, description: answer.notice, text: answer.notice, resume: false })
        await ctx.session.synthetic({ sessionID, description: 'Bushi sent the agent back to finish this turn', text: answer.reason })
      } else if (answer?.notice) {
        later({ description: answer.notice, text: answer.notice })
      } else if (!answer && !warned.has(sessionID)) {
        warned.add(sessionID)
        later({
          description: 'Bushi did not check the end of a turn',
          text: 'Bushi did not check the end of a turn, so make sure yourself that the reply declares its risk. Tell the user, and ask them to run bushi doctor --runtime opencode.',
        })
      }
    } catch {
      // The end of the turn matters more than what bushi would have asked for.
    }
  })
}

// recordStart leaves what doctor reads to tell a plugin that runs from one OpenCode could not load, which it does
// not report. It stays out of plugins/, where a write makes OpenCode load the plugins again.
function recordStart(configDir, opencode, complete) {
  const dir = path.join(configDir, 'bushi')
  const target = path.join(dir, 'plugin-started.json')
  if (!complete) return rmSync(target, { force: true })
  const partial = target + '.' + process.pid
  mkdirSync(dir, { recursive: true })
  writeFileSync(partial, JSON.stringify({ plugin: createHash('sha256').update(source).digest('hex'), opencode }))
  renameSync(partial, target)
}

export default {
  id: 'bushi',
  setup: async (ctx) => {
    const settings = JSON.parse(beside('settings.json'))
    await guardCalls(ctx, settings)
    // An error in setup or in a change makes OpenCode unload the whole plugin, guard included, so none may leave here.
    let complete = true
    // The main sessions sent back since their last prompt.
    const sentBack = new Set()
    // The verifiers that rest while their own work runs.
    const waiting = new Set()
    const attempt = async (step) => {
      try {
        await step()
      } catch (error) {
        complete = false
        console.error('bushi:', error)
      }
    }
    await attempt(async () => {
      const instructions = beside('instructions.md')
      await ctx.agent.transform((agents) => attempt(() => addInstructions(agents, instructions)))
    })
    if (settings.general) await attempt(() => ctx.agent.transform((agents) => attempt(() => setGeneral(agents, settings.general))))
    await attempt(() => relayPrompts(ctx, settings, sentBack, waiting))
    await attempt(() => watchSteps(ctx, settings))
    await attempt(() => keepTasks(ctx, settings))
    await attempt(() => leanReviewer(ctx))
    await attempt(() => checkTurns(ctx, settings, sentBack, waiting))
    if (settings.docs) await attempt(() => ctx.mcp.transform((servers) => attempt(() => addDocs(servers, settings.docs))))
    if (settings.engram) await attempt(() => ctx.mcp.transform((servers) => attempt(() => addEngram(servers, settings.configDir))))
    await attempt(() => recordStart(settings.configDir, ctx.app.version, complete))
  },
}
