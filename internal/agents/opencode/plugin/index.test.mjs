import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { suite, test as alone } from 'node:test'
import { pathToFileURL } from 'node:url'

// Most of a test's time is waiting for a process or a timeout, so they run together, in the suite at the end; a
// test that changes process.env runs alone.
const together = []
const test = (name, run) => together.push([name, run])

const tempDir = () => fs.mkdtempSync(path.join(os.tmpdir(), 'plugin-'))

const source = new URL('./index.js', import.meta.url)

// load installs the plugin as Bushi does, with its files beside it, and imports it from there.
async function load(settings = {}) {
  const dir = settings.configDir ?? tempDir()
  fs.copyFileSync(source, path.join(dir, 'index.js'))
  fs.writeFileSync(path.join(dir, 'package.json'), '{"type":"module"}')
  fs.writeFileSync(path.join(dir, 'instructions.md'), 'BUSHI RULES')
  fs.writeFileSync(path.join(dir, 'settings.json'), JSON.stringify({ bin: '/no/bushi', configDir: dir, ...settings }))
  // The query keeps two loads from one directory apart in the module cache.
  return (await import(pathToFileURL(path.join(dir, 'index.js')).href + '?' + Math.random())).default
}

// host is the part of OpenCode's plugin context the plugin uses, over plain maps.
function host({ agents = {}, servers = {}, parents = {}, roles = {}, history = {}, models = [] } = {}) {
  const hooks = {}
  const told = []
  const editor = (items) => ({
    get: (id) => items[id],
    list: () => Object.entries(items),
    set: (id, value) => { items[id] = value },
    update: (id, change) => change((items[id] ??= {})),
  })
  return {
    agents,
    servers,
    hooks,
    told,
    ctx: {
      app: { version: '2.6.7' },
      location: { directory: '/repo' },
      session: {
        get: async ({ sessionID }) => ({ id: sessionID, parentID: parents[sessionID], agent: roles[sessionID] }),
        synthetic: async (message) => { told.push(message) },
        context: async ({ sessionID }) => history[sessionID] ?? [],
        hook: async (name, run) => { hooks[name] = run },
      },
      tool: { hook: async (name, run) => { hooks[name] = run } },
      agent: { transform: async (change) => change(editor(agents)) },
      model: { list: async () => ({ data: models }) },
      mcp: { transform: async (change) => change(editor(servers)) },
    },
  }
}

const docs = { name: 'context7', url: 'https://docs.example/mcp' }

test('Engram is registered with its tools offered directly', async () => {
  const configDir = tempDir()
  fs.mkdirSync(path.join(configDir, 'bushi'))
  const setup = path.join(configDir, 'bushi', 'engram-server.json')
  fs.writeFileSync(setup, JSON.stringify({ mcp: { engram: { type: 'local', enabled: true, command: ['/b/engram', 'mcp'] } } }))
  const servers = async (engram, own) => {
    const h = host({ servers: own ? { engram: own } : {} })
    await (await load({ configDir, engram })).setup(h.ctx)
    return h.servers.engram
  }
  assert.deepEqual(await servers(true), { type: 'local', command: ['/b/engram', 'mcp'], codemode: false })
  const own = { type: 'local', command: ['mine'], disabled: true }
  assert.deepEqual(await servers(true, { ...own }), { ...own, codemode: false })
  assert.deepEqual(await servers(true, { ...own, codemode: true }), { ...own, codemode: true })
  assert.deepEqual(await servers(false, { ...own }), own)
  assert.equal(await servers(false), undefined)
  for (const broken of ['{', '{}']) {
    fs.writeFileSync(setup, broken)
    assert.equal(await servers(true), undefined)
  }
  assert.equal(JSON.parse(fs.readFileSync(path.join(configDir, 'bushi', 'plugin-started.json'))).opencode, '2.6.7')
})

test('build and plan get the instructions, and plan keeps its own text', async () => {
  const h = host({ agents: { build: {}, plan: { instructions: { selected: 'PLAN MODE', unselected: 'PLAN ENDED' } }, general: {} } })
  await (await load()).setup(h.ctx)
  assert.equal(h.agents.build.instructions, 'BUSHI RULES')
  assert.deepEqual(h.agents.plan.instructions, { selected: 'PLAN MODE\n\nBUSHI RULES', unselected: 'PLAN ENDED' })
  assert.deepEqual(h.agents.general, {})
})

test('instructions another plugin gave build are kept', async () => {
  const h = host({ agents: { build: { instructions: 'THEIRS' }, plan: { instructions: 'PLAIN' } } })
  await (await load()).setup(h.ctx)
  assert.equal(h.agents.build.instructions, 'THEIRS\n\nBUSHI RULES')
  assert.equal(h.agents.plan.instructions, 'PLAIN\n\nBUSHI RULES')
})

test('build and plan say in the agent list that they work with Bushi', async () => {
  const h = host({ agents: { build: { description: 'The default agent.' }, plan: {}, general: { description: 'Helper.' } } })
  await (await load()).setup(h.ctx)
  assert.equal(h.agents.build.description, '(with Bushi) The default agent.')
  assert.equal(h.agents.plan.description, '(with Bushi)')
  assert.deepEqual(h.agents.general, { description: 'Helper.' })
})

test('the general agent runs with the model chosen in Bushi, unless the user configured one', async () => {
  const general = { providerID: 'acme', id: 'x', variant: 'high' }
  const own = { providerID: 'mine', id: 'y' }
  const after = async (agents, settings) => {
    const h = host({ agents })
    await (await load(settings)).setup(h.ctx)
    return h.agents
  }
  assert.deepEqual(await after({ general: { description: 'Helper.' } }, { general }), { general: { description: 'Helper.', model: general } })
  assert.deepEqual(await after({ general: { model: own } }, { general }), { general: { model: own } })
  assert.deepEqual(await after({ general: {} }), { general: {} })
  assert.deepEqual(await after({}, { general }), {})
})

test('an agent the user removed is not brought back', async () => {
  const h = host({ agents: { build: {} } })
  await (await load()).setup(h.ctx)
  assert.deepEqual(Object.keys(h.agents), ['build'])
})

test('the documentation server is added without sign-in and with its tools in view', async () => {
  const h = host()
  await (await load({ docs })).setup(h.ctx)
  assert.deepEqual(h.servers, { context7: { type: 'remote', url: docs.url, oauth: false, codemode: false } })
})

test("the user's own documentation server is left alone, by name or by address", async () => {
  for (const servers of [{ context7: { type: 'local', command: ['mine'] } }, { docs: { type: 'remote', url: docs.url } }]) {
    const before = structuredClone(servers)
    const h = host({ servers })
    await (await load({ docs })).setup(h.ctx)
    assert.deepEqual(h.servers, before)
  }
})

test('no documentation server is added when the install left it out', async () => {
  const h = host()
  await (await load()).setup(h.ctx)
  assert.deepEqual(h.servers, {})
})

// fakeScript is the one executable every fakeBushi links to: macOS scans each new executable for some 300 ms
// before its first run.
const fakeScript = path.join(tempDir(), 'fake')
fs.writeFileSync(fakeScript, '#!/bin/sh\ndir=${0%/*}\ncat > "$dir/asked"\necho "$*" > "$dir/args"\n. "$dir/body"\n', { mode: 0o755 })

// fakeBushi is a bushi that saves what it is asked beside it and then runs body.
function fakeBushi(body) {
  const dir = tempDir()
  const bin = path.join(dir, 'bushi')
  fs.symlinkSync(fakeScript, bin)
  fs.writeFileSync(path.join(dir, 'body'), body + '\n')
  return { bin, configDir: tempDir(), asked: () => JSON.parse(fs.readFileSync(path.join(dir, 'asked'), 'utf8')), args: () => fs.readFileSync(path.join(dir, 'args'), 'utf8').trim(), ran: () => fs.existsSync(path.join(dir, 'asked')) }
}

// unrunnable is a bushi the system refuses to start, as one an upgrade left half written: spawning it throws at once.
function unrunnable() {
  const bin = path.join(tempDir(), 'bushi')
  fs.writeFileSync(bin, Buffer.from([0, 1, 2, 3]), { mode: 0o755 })
  return { bin, configDir: tempDir() }
}

const shellCall = (change = {}) => ({ tool: 'shell', codemode: false, sessionID: 's1', agent: 'build', id: 'c1', input: { command: 'git push', workdir: 'sub' }, ...change })

async function started({ bin, configDir }, parts) {
  const h = host(parts)
  await (await load({ bin, configDir })).setup(h.ctx)
  return h
}

test('a shell call is put to bushi with its session, and runs when bushi has nothing to say', async () => {
  const bushi = fakeBushi('echo {}')
  const h = await started(bushi)
  await h.hooks['execute.before'](shellCall())
  assert.equal(bushi.args(), 'hook --runtime opencode pre-tool-use-bash')
  assert.deepEqual(bushi.asked(), {
    configDir: bushi.configDir, sessionID: 's1', agent: 'build', callID: 'c1', cwd: '/repo', tool: 'shell', input: { command: 'git push', workdir: 'sub' },
  })
  const after = { ...shellCall(), status: 'completed', result: { content: [{ type: 'text', text: 'done' }] } }
  await h.hooks['execute.after'](after)
  assert.deepEqual(after.result.content, [{ type: 'text', text: 'done' }])
  assert.deepEqual(h.told, [])
})

test("a child session's call names its parent", async () => {
  const bushi = fakeBushi('echo {}')
  const h = await started(bushi, { parents: { s2: 's1' } })
  await h.hooks['execute.before'](shellCall({ sessionID: 's2', agent: 'bushi-writer' }))
  assert.equal(bushi.asked().parentID, 's1')
})

test('a refusal stops the call with the reason bushi gives', async () => {
  const h = await started(fakeBushi(`echo '{"deny":true,"reason":"it force-pushes main"}'`))
  await assert.rejects(h.hooks['execute.before'](shellCall()), { message: 'it force-pushes main' })
  assert.deepEqual(h.told, [])
})

test('a session OpenCode cannot look up does not stop the call', async () => {
  for (const get of [() => { throw new Error('gone') }, async () => { throw new Error('gone') }]) {
    const bushi = fakeBushi('echo {}')
    const h = host()
    h.ctx.session.get = get
    await (await load(bushi)).setup(h.ctx)
    await h.hooks['execute.before'](shellCall())
    assert.equal(bushi.asked().parentID, undefined)
  }
})

test('an edit is put to bushi before it runs, whichever tool makes it', async () => {
  for (const [tool, input] of [['edit', { path: 'a', oldString: 'x', newString: 'y' }], ['write', { path: 'a', content: 'x' }], ['patch', { patchText: '*** Begin Patch' }]]) {
    const bushi = fakeBushi(`echo '{"deny":true,"reason":"not yours"}'`)
    const h = await started(bushi)
    await assert.rejects(h.hooks['execute.before'](shellCall({ tool, input })), { message: 'not yours' })
    assert.equal(bushi.args(), 'hook --runtime opencode pre-tool-use-edit')
    assert.equal(bushi.asked().tool, tool)
    assert.deepEqual(bushi.asked().input, input)
  }
})

test('a launch is put to bushi before it runs, and what it says of one that runs reaches the agent', async () => {
  const launch = shellCall({ tool: 'subagent', input: { agent: 'bushi-writer', description: 'x', prompt: 'build T1', sessionID: 'ses_1' } })
  const refusing = fakeBushi(`echo '{"deny":true,"reason":"no surfaces"}'`)
  await assert.rejects((await started(refusing)).hooks['execute.before'](launch), { message: 'no surfaces' })
  assert.equal(refusing.args(), 'hook --runtime opencode pre-tool-use-agent')
  assert.deepEqual(refusing.asked().input, launch.input)
  const h = await started(fakeBushi(`echo '{"context":"send it T1"}'`))
  await h.hooks['execute.before'](launch)
  const after = { ...launch, status: 'completed', result: { content: [] } }
  await h.hooks['execute.after'](after)
  assert.deepEqual(after.result.content, [{ type: 'text', text: 'send it T1' }])
})

test('a finished edit is put to bushi, and what it finds follows the result', async () => {
  for (const tool of ['edit', 'write', 'patch']) {
    const bushi = fakeBushi(`echo '{"context":"fix it"}'`)
    const h = await started(bushi, { parents: { s2: 's1' } })
    const input = { path: 'a' }
    const after = { ...shellCall({ tool, input, sessionID: 's2' }), status: 'completed', result: { content: [{ type: 'text', text: 'done' }] } }
    await h.hooks['execute.after'](after)
    assert.equal(bushi.args(), 'hook --runtime opencode post-tool-use')
    assert.deepEqual(bushi.asked(), { configDir: bushi.configDir, sessionID: 's2', parentID: 's1', agent: 'build', callID: 'c1', cwd: '/repo', tool, input })
    assert.deepEqual(after.result.content, [{ type: 'text', text: 'done' }, { type: 'text', text: 'fix it' }])
  }
})

test('a finished shell call is put to bushi', async () => {
  const bushi = fakeBushi(`echo '{"context":"12 lines left"}'`)
  const h = await started(bushi)
  const after = { ...shellCall(), status: 'completed', result: { content: [] } }
  await h.hooks['execute.after'](after)
  assert.equal(bushi.args(), 'hook --runtime opencode post-tool-use-bash')
  assert.deepEqual(bushi.asked().input, { command: 'git push', workdir: 'sub' })
  assert.deepEqual(after.result.content, [{ type: 'text', text: '12 lines left' }])
})

test('what bushi said before an edit and after it reach the agent together', async () => {
  const h = await started(fakeBushi(`case "$*" in *pre-*) echo '{"context":"before"}';; *) echo '{"context":"after"}';; esac`))
  await h.hooks['execute.before'](shellCall({ tool: 'edit' }))
  const after = { ...shellCall({ tool: 'edit' }), status: 'completed', result: { content: [] } }
  await h.hooks['execute.after'](after)
  assert.deepEqual(after.result.content, [{ type: 'text', text: 'before\n\nafter' }])
})

test('an edit that failed is not put to bushi', async () => {
  const bushi = fakeBushi('echo {}')
  const h = await started(bushi)
  await h.hooks['execute.after']({ ...shellCall({ tool: 'edit' }), status: 'error', error: { message: 'no match' } })
  assert.equal(bushi.ran(), false)
})

test('a bushi that cannot answer after an edit leaves the result alone and is reported once', async () => {
  const h = await started({ bin: '/no/bushi', configDir: tempDir() })
  for (const id of ['c1', 'c2']) {
    const after = { ...shellCall({ tool: 'edit', id }), status: 'completed', result: { content: [] } }
    await h.hooks['execute.after'](after)
    assert.deepEqual(after.result.content, [])
  }
  assert.equal(h.told.length, 1)
  assert.match(h.told[0].text, /bushi doctor --runtime opencode/)
})

test('a read is put to bushi before it runs, and its notice follows the result', async () => {
  const refusing = fakeBushi(`echo '{"deny":true,"reason":"a secret"}'`)
  const read = shellCall({ tool: 'read', input: { path: '.env' } })
  await assert.rejects((await started(refusing)).hooks['execute.before'](read), { message: 'a secret' })
  assert.equal(refusing.args(), 'hook --runtime opencode pre-tool-use-read')
  assert.deepEqual(refusing.asked().input, { path: '.env' })
  const h = await started(fakeBushi(`echo '{"context":"a secret"}'`))
  await h.hooks['execute.before'](read)
  const after = { ...read, status: 'completed', result: { content: [] } }
  await h.hooks['execute.after'](after)
  assert.deepEqual(after.result.content, [{ type: 'text', text: 'a secret' }])
})

test('a search asks bushi about its path first, and loses what it found in secret files', async () => {
  const grep = shellCall({ tool: 'grep', input: { pattern: 'fake', path: '~/.ssh' } })
  await assert.rejects((await started(fakeBushi(`echo '{"deny":true,"reason":"a secret"}'`))).hooks['execute.before'](grep), { message: 'a secret' })
  const match = (file, line, text) => ({ entry: { path: file, type: 'file' }, line, text, submatches: [] })
  const found = [match('a.txt', 1, 'fake a'), match('.env', 1, 'TOKEN=fake'), match('.env', 2, '/repo/a.txt:'), match('a.txt', 3, 'fake b'), match('../b.txt', 2, 'fake c')]
  const long = (count) => ({ ...match('a.txt', 1, 'x'.repeat(2001)), submatches: Array(count).fill({}) })
  const entries = [{ path: '.env', type: 'file' }, { path: 'a.txt', type: 'file' }]
  const cases = [
    ['grep', found, ['/repo/a.txt', '/repo/.env', '/b.txt'], 'Found 3 matches\n/repo/a.txt:\n  Line 1: fake a\n  Line 3: fake b\n\n/b.txt:\n  Line 2: fake c'],
    ['grep', [found[1], long(1), long(3), long(100), { ...found[0], submatches: [{}, {}] }], ['/repo/.env', '/repo/a.txt'],
      `Found 4 matches\n/repo/a.txt:\n  Line 1: ${long(1).text}\n  Line 1 (3 matches, showing the first): ${long(3).text}\n  Line 1 (100+ matches, showing the first): ${long(3).text}\n  Line 1: fake a`],
    ['grep', found.slice(1, 3), ['/repo/.env'], 'No other results'],
    ['glob', entries, ['/repo/.env', '/repo/a.txt'], '/repo/a.txt'],
  ]
  for (const [tool, output, paths, text] of cases) {
    const bushi = fakeBushi(`echo '{"omit":["/repo/.env"],"context":"left out: 1"}'`)
    const after = { ...shellCall({ tool, input: { pattern: 'x' } }), status: 'completed', result: { output, content: [{ type: 'text', text: 'TOKEN=fake'.repeat(2000) }], metadata: { truncated: false } } }
    await (await started(bushi)).hooks['execute.after'](after)
    assert.equal(bushi.args(), 'hook --runtime opencode post-tool-use-search')
    assert.deepEqual(bushi.asked().input, { paths })
    assert.deepEqual(after.result.content, [{ type: 'text', text }, { type: 'text', text: 'left out: 1' }])
    assert.deepEqual(after.result.output, output.filter((o) => (o.entry ?? o).path !== '.env'))
  }
})

test('a search cut short stays cut short without its secret files', async () => {
  const output = ['.env', 'a.txt', 'b.txt'].map((path) => ({ path, type: 'file' }))
  for (const [length, truncated, files, shown] of [[200, true, '/repo/a.txt\n/repo/b.txt', 2], [14, false, '/repo/a.txt', 1]]) {
    const after = { ...shellCall({ tool: 'glob', input: { pattern: '*' } }), status: 'completed', result: { output, content: [{ type: 'text', text: 'x'.repeat(length) }], metadata: { truncated } } }
    await (await started(fakeBushi(`echo '{"omit":["/repo/.env"]}'`))).hooks['execute.after'](after)
    assert.deepEqual(after.result.content, [{ type: 'text', text: `${files}\n\n(Results are truncated: showing first ${shown} results. Consider using a more specific path or pattern.)` }])
  }
})

test('an answer longer than a megabyte still leaves files out', async () => {
  const after = { ...shellCall({ tool: 'glob', input: { pattern: '*' } }), status: 'completed', result: { output: [{ path: '.env' }], content: [{ type: 'text', text: '/repo/.env' }], metadata: {} } }
  await (await started(fakeBushi(`printf '{"omit":["/repo/.env"]}'; head -c 2000000 /dev/zero | tr '\\0' ' '`))).hooks['execute.after'](after)
  assert.deepEqual(after.result.output, [])
})

test('a search with no secret in it, or with a bushi that cannot answer, keeps its result', async () => {
  for (const [body, told] of [["echo '{}'", 0], ['exit 1', 1]]) {
    const h = await started(fakeBushi(body))
    const result = { output: [{ path: 'a.txt', type: 'file' }], content: [{ type: 'text', text: 'as it was' }], metadata: {} }
    const after = { ...shellCall({ tool: 'glob', input: { pattern: '*' } }), status: 'completed', result }
    await h.hooks['execute.after'](after)
    assert.equal(after.result, result)
    assert.equal(h.told.length, told)
  }
  const bushi = fakeBushi("echo '{}'")
  await (await started(bushi)).hooks['execute.after']({ ...shellCall({ tool: 'grep', input: { pattern: 'x' } }), status: 'completed', result: { output: [], content: [], metadata: {} } })
  assert.equal(bushi.ran(), false)
})

test('a tool that touches no file is not put to bushi', async () => {
  const bushi = fakeBushi('echo {}')
  const h = await started(bushi)
  await h.hooks['execute.before'](shellCall({ tool: 'webfetch', input: { url: 'https://example.com' } }))
  assert.equal(bushi.ran(), false)
})

test("a notice follows the call's result once, and reaches the session when the result cannot carry it", async () => {
  const h = await started(fakeBushi(`case "$*" in *pre-*) echo '{"notice":"seen","context":"told"}';; *) echo {};; esac`))
  await h.hooks['execute.before'](shellCall())
  const first = { ...shellCall(), status: 'completed', result: { content: [{ type: 'text', text: 'done' }] } }
  await h.hooks['execute.after'](first)
  assert.deepEqual(first.result.content, [{ type: 'text', text: 'done' }, { type: 'text', text: 'seen\n\ntold' }])
  const again = { ...shellCall(), status: 'completed', result: { content: [] } }
  await h.hooks['execute.after'](again)
  assert.deepEqual(again.result.content, [])
  for (const change of [{ status: 'error', error: { message: 'stopped' } }, { status: 'completed', codemode: true, result: { content: [] } }]) {
    h.told.length = 0
    await h.hooks['execute.before'](shellCall())
    await h.hooks['execute.after']({ ...shellCall(), ...change })
    assert.equal(h.told.length, 1)
    assert.equal(h.told[0].text, 'seen\n\ntold')
    assert.equal(h.told[0].resume, false)
  }
})

test('a bushi that is missing, silent, broken or too slow lets the call run and is reported once a session', async () => {
  for (const [bushi, why] of [
    [{ bin: '/no/bushi', configDir: tempDir() }, 'missing'], [fakeBushi(':'), 'silent'], [fakeBushi('echo nonsense'), 'broken'],
    [fakeBushi('echo {}; exit 3'), 'failing'], [fakeBushi('exec sleep 30'), 'slow'], [unrunnable(), 'cut short'],
    [{ bin: path.join(unrunnable().bin, 'bushi'), configDir: tempDir() }, 'under a file'],
  ]) {
    const h = await started(bushi)
    const start = Date.now()
    await h.hooks['execute.before'](shellCall())
    assert.ok(Date.now() - start < 10000, why)
    if (why !== 'slow') await h.hooks['execute.before'](shellCall({ id: 'c2' }))
    assert.equal(h.told.length, 1, why)
    assert.equal(h.told[0].sessionID, 's1')
    assert.equal(h.told[0].resume, false)
    assert.match(h.told[0].text, /Bushi did not check/)
    assert.match(h.told[0].text, /bushi doctor --runtime opencode/)
    assert.ok(h.told[0].description, why)
  }
})

const typed = (change = {}) => ({ sessionID: 's1', messageID: 'm1', prompt: { text: 'ok, stacked' }, delivery: 'queue', ...change })

test('a prompt the user types is put to bushi', async () => {
  const bushi = fakeBushi('echo {}')
  const h = await started(bushi)
  await h.hooks.prompt(typed())
  assert.equal(bushi.args(), 'hook --runtime opencode user-prompt-submit')
  assert.deepEqual(bushi.asked(), { configDir: bushi.configDir, sessionID: 's1', cwd: '/repo', prompt: 'ok, stacked' })
  assert.deepEqual(h.told, [])
})

test("a prompt the user did not type in the main session is not put to bushi", async () => {
  const lookups = [() => { throw new Error('gone') }, async () => { throw new Error('gone') }, async () => undefined]
  for (const [event, get] of [
    [typed({ sessionID: 's2' })], [typed({ metadata: { sessionOrigin: { sessionID: 's7' } } })], ...lookups.map((get) => [typed(), get]),
  ]) {
    const bushi = fakeBushi('echo {}')
    const h = host({ parents: { s2: 's1' } })
    if (get) h.ctx.session.get = get
    await (await load(bushi)).setup(h.ctx)
    await h.hooks.prompt(event)
    assert.equal(bushi.ran(), false)
  }
})

const child = { parents: { s2: 's1' }, roles: { s2: 'bushi-writer' } }

test("a writer's prompt is put to bushi with its parent", async () => {
  const bushi = fakeBushi('echo {}')
  const h = await started(bushi, child)
  await h.hooks.prompt(typed({ sessionID: 's2', prompt: { text: 'build T1' } }))
  assert.equal(bushi.args(), 'hook --runtime opencode subagent-start')
  assert.deepEqual(bushi.asked(), { configDir: bushi.configDir, sessionID: 's2', parentID: 's1', agent: 'bushi-writer', cwd: '/repo', prompt: 'build T1' })
  assert.deepEqual(h.told, [])
})

test("a bushi that cannot answer never stops a writer's prompt, and its parent is told once", async () => {
  const h = await started(fakeBushi('exit 3'), child)
  await h.hooks.prompt(typed({ sessionID: 's2' }))
  await h.hooks.prompt(typed({ sessionID: 's2' }))
  assert.equal(h.told.length, 1)
  assert.equal(h.told[0].sessionID, 's1')
  assert.equal(h.told[0].resume, false)
  assert.match(h.told[0].text, /did not see what a subagent was asked/)
  assert.match(h.told[0].text, /bushi doctor --runtime opencode/)
})

test('a bushi that cannot answer never stops a prompt, and the session is told once', async () => {
  for (const bushi of [{ bin: '/no/bushi', configDir: tempDir() }, fakeBushi('exit 3'), unrunnable()]) {
    const h = await started(bushi)
    // OpenCode may hold the session until the hook returns, so a message to it must not be waited for.
    h.ctx.session.synthetic = (message) => { h.told.push(message); return new Promise(() => {}) }
    await h.hooks.prompt(typed())
    await h.hooks.prompt(typed())
    assert.equal(h.told.length, 1)
    assert.match(h.told[0].text, /did not see the user's message/)
    assert.match(h.told[0].text, /bushi doctor --runtime opencode/)
  }
  const h = await started(fakeBushi('exit 3'))
  h.ctx.session.synthetic = () => { throw new Error('closed') }
  await h.hooks.prompt(typed())
  await h.hooks.prompt(typed({ prompt: undefined }))
})

// step runs the hook before a model step of a session and returns what it adds to it.
async function step(h, sessionID = 's1') {
  const event = { sessionID, first: true, messages: [] }
  await h.hooks['experimental.step'](event)
  return event.messages
}

test('the first step of a session carries what bushi says of its task, once', async () => {
  const bushi = fakeBushi(`echo '{"notice":"SEEN","context":"TASK"}'`)
  const h = await started(bushi, { history: { s2: [{ type: 'user' }] } })
  assert.deepEqual(await step(h), [{ text: 'TASK' }, { text: 'SEEN', description: 'SEEN' }])
  assert.equal(bushi.args(), 'hook --runtime opencode session-start')
  assert.deepEqual(bushi.asked(), { configDir: bushi.configDir, sessionID: 's1', cwd: '/repo', source: 'startup' })
  assert.deepEqual(await step(h), [])
  assert.equal((await step(h, 's2')).length, 2)
  assert.equal(bushi.asked().source, 'resume')
  assert.deepEqual(h.told, [])
})

test('a first step bushi has nothing to say on stays as it was', async () => {
  assert.deepEqual(await step(await started(fakeBushi('echo {}'))), [])
})

const compacted = (id, status = 'completed') => ({ type: 'compaction', id, status })

test('a session that was compacted is told its task again, once for each compaction', async () => {
  const bushi = fakeBushi(`echo '{"context":"TASK"}'`)
  const history = { s1: [] }
  const h = await started(bushi, { history })
  await step(h)
  for (const [messages, told] of [
    [[{ type: 'user' }, compacted('c0', 'running')], 0], [[compacted('c0', 'failed')], 0], [[compacted('c1')], 1], [[compacted('c1'), { type: 'user' }], 0], [[compacted('c2')], 1],
  ]) {
    history.s1 = messages
    assert.equal((await step(h)).length, told)
    if (told) assert.equal(bushi.asked().source, 'compact')
  }
  // A server that starts on a compacted session resumes it.
  const again = await started(bushi, { history })
  await step(again)
  assert.equal(bushi.asked().source, 'resume')
  assert.deepEqual(await step(again), [])
})

const reply = (tokens, id = 'm') => ({ type: 'assistant', model: { providerID: 'p', id }, tokens })

test("each step puts the last reply's tokens and its model's limit to bushi, and carries the zone it tells", async () => {
  const bushi = fakeBushi(`echo '{"notice":"ZONE","context":"ZONE"}'`)
  const history = { s1: [] }
  const models = [
    { providerID: 'q', id: 'm', limit: { context: 7, output: 1 } }, { providerID: 'p', id: 'm', limit: { context: 100, output: 4 } },
    { providerID: 'p', id: 'in', limit: { input: 60, context: 100, output: 4 } }, { providerID: 'p', id: 'wide', limit: { input: 200, context: 100, output: 4 } },
  ]
  const h = await started(bushi, { history, models })
  await step(h)
  assert.equal(bushi.args(), 'hook --runtime opencode session-start')
  const tokens = { input: 5, output: 9, reasoning: 9, cache: { read: 20, write: 3 } }
  for (const [id, limit] of [['m', 100], ['in', 60], ['wide', 100], ['gone', 0]]) {
    history.s1 = [{ type: 'user' }, reply({ ...tokens, input: 1 }), reply(tokens, id), reply(undefined), { type: 'user' }]
    assert.deepEqual(await step(h), [{ text: 'ZONE', description: 'ZONE' }])
    assert.equal(bushi.args(), 'hook --runtime opencode post-tool-batch')
    assert.deepEqual(bushi.asked(), { configDir: bushi.configDir, sessionID: 's1', cwd: '/repo', usage: { tokens: 28, limit } })
  }
})

test('a step without a zone to tell adds nothing, and a bushi that cannot read it is reported once', async () => {
  const history = { s1: [reply({ input: 5, output: 9, reasoning: 9, cache: { read: 20, write: 3 } })] }
  assert.deepEqual(await step(await started(fakeBushi('echo {}'), { history })), [])
  const h = await started(fakeBushi('[ "$4" = session-start ] && echo {}'), { history })
  const [said, ...more] = await step(h)
  assert.match(said.text, /did not read how full the context is/)
  assert.match(said.text, /bushi doctor --runtime opencode/)
  assert.ok(said.description)
  assert.deepEqual([...more, ...(await step(h))], [])
})

alone('unless the counter is turned off, a session is told what is left of its context each time it used 5% more', async () => {
  const bushi = fakeBushi(`case "$*" in *context-left) echo '{"context":"LEFT"}';; *) echo '{}';; esac`)
  const text = (length) => ({ type: 'text', text: 'x'.repeat(length) })
  const used = (input) => [
    reply({ input: 1, output: 1, reasoning: 1, cache: { read: 0, write: 0 } }),
    { ...reply({ input, output: 9, reasoning: 2, cache: { read: 20, write: 3 } }), content: [text(1000), { type: 'tool', state: { status: 'completed', input: {}, content: [text(100), { type: 'file' }] } }, { type: 'tool', state: { status: 'running', input: {} } }] },
    { type: 'synthetic', text: 'x'.repeat(10) }, { type: 'user', text: 'x'.repeat(5) }, { type: 'shell', command: 'ls', output: { output: 'x'.repeat(40) } },
  ]
  const history = { s1: used(77), s2: used(77), s3: [] }
  const setup = { history, parents: { s2: 's1', s3: 's1' }, roles: { s2: 'bushi-writer' }, models: [{ providerID: 'p', id: 'm', limit: { context: 1000 } }] }
  const h = await started(bushi, setup)
  assert.deepEqual(await step(h, 's3'), [])
  for (const [session, more] of [['s1', { agent: 'build' }], ['s2', { parentID: 's1', agent: 'bushi-writer' }]]) {
    setup.roles.s1 = 'build'
    assert.deepEqual(await step(h, session), [{ text: 'LEFT' }])
    assert.equal(bushi.args(), 'hook --runtime opencode context-left')
    assert.deepEqual(bushi.asked(), { configDir: bushi.configDir, sessionID: session, ...more, cwd: '/repo', usage: { tokens: 111, limit: 1000 }, added: 155 })
    for (const [input, told] of [[77, 0], [126, 0], [127, 1], [130, 0], [20, 1], [60, 0]]) {
      history[session] = used(input)
      assert.equal((await step(h, session)).length, told, `${session} at ${input}`)
    }
  }
  history.s1 = used(500)
  const zone = await started(fakeBushi(`case "$*" in *post-tool-batch) echo '{"notice":"ZONE","context":"ZONE"}';; *context-left) echo '{"context":"LEFT"}';; *) echo '{}';; esac`), setup)
  assert.deepEqual(await step(zone), [{ text: 'ZONE', description: 'ZONE' }])
  assert.deepEqual(await step(await started(fakeBushi('exit 3'), setup), 's2'), [])
  const unlimited = fakeBushi(`echo '{"context":"LEFT"}'`)
  assert.deepEqual(await step(await started(unlimited, { ...setup, models: [] }), 's2'), [])
  assert.equal(unlimited.ran(), false)
  process.env.BUSHI_CONTEXT_COUNTER = '0'
  try {
    history.s1 = used(77)
    history.s2 = used(77)
    const off = await started(bushi, setup)
    assert.deepEqual(await step(off), [])
    assert.equal(bushi.args(), 'hook --runtime opencode post-tool-batch')
    const quiet = fakeBushi('echo {}')
    assert.deepEqual(await step(await started(quiet, setup), 's2'), [])
    assert.equal(quiet.ran(), false)
  } finally {
    delete process.env.BUSHI_CONTEXT_COUNTER
  }
})

const RULES = 'PROJECT RULES'
const MCP = 'HOW TO USE THE SERVERS'
const request = (agent, metadata = { experimental: { instructions: [{ key: 'core/instructions', text: RULES }, { key: 'core/mcp-guidance', text: MCP }, { key: 'core/date', text: 'TODAY' }] } }) => ({
  sessionID: 's1',
  agent,
  tools: { read: {}, glob: {}, grep: {}, shell: {}, subagent: {}, engram_mem_save: {}, automation_create: {} },
  system: [{ type: 'text', text: 'ROLE' }, { type: 'text', text: [RULES, MCP, 'TODAY'].join('\n\n'), metadata }],
  options: { claudeCodeInstructions: ['ROLE', RULES, MCP, 'TODAY'].join('\n\n'), effort: 'high', nested: { copy: RULES } },
})

test('the reviewer starts with the reading tools alone and without the instructions it does not need, wherever the provider keeps them', async () => {
  const h = host()
  await (await load()).setup(h.ctx)
  const event = request('bushi-review-lens')
  await h.hooks.context(event)
  assert.deepEqual(Object.keys(event.tools), ['read', 'glob', 'grep', 'shell'])
  const sent = JSON.stringify([event.system.map((p) => p.text), event.options])
  assert.equal(sent.includes(RULES) || sent.includes(MCP), false)
  assert.equal(event.system[0].text, 'ROLE')
  assert.match(event.system[1].text, /TODAY/)
  assert.match(event.options.claudeCodeInstructions, /ROLE[^]*TODAY/)
  assert.equal(event.options.effort, 'high')
})

test('the reviewer that coordinates starts as light, and can still launch its lenses', async () => {
  const h = host()
  await (await load()).setup(h.ctx)
  const event = request('bushi-reviewer')
  await h.hooks.context(event)
  assert.deepEqual(Object.keys(event.tools), ['read', 'glob', 'grep', 'shell', 'subagent'])
  assert.equal(JSON.stringify([event.system.map((p) => p.text), event.options]).includes(RULES), false)
})

test('every other agent keeps its tools and instructions', async () => {
  const h = host()
  await (await load()).setup(h.ctx)
  for (const event of [request('build'), request('bushi-explorer')]) {
    const before = structuredClone(event)
    await h.hooks.context(event)
    assert.deepEqual(event, before)
  }
})

test('the reviewer keeps its instructions when their source is not listed, and the log says so once', async (t) => {
  const h = host()
  await (await load()).setup(h.ctx)
  const log = t.mock.method(console, 'error', () => {})
  for (let i = 0; i < 2; i++) {
    const event = request('bushi-review-lens', {})
    await h.hooks.context(event)
    assert.match(event.system[1].text, new RegExp(RULES))
  }
  assert.equal(log.mock.callCount(), 1)
  assert.match(String(log.mock.calls[0].arguments), /bushi-review-lens runs with the project's instructions/)
})

test('a request of an unexpected shape never fails the reviewer', async (t) => {
  t.mock.method(console, 'error', () => {})
  const h = host()
  await (await load()).setup(h.ctx)
  const frozen = request('bushi-review-lens')
  Object.freeze(frozen.options)
  for (const event of [request('bushi-review-lens', { experimental: { instructions: [null] } }), frozen, { agent: 'bushi-review-lens' }]) await h.hooks.context(event)
})

test('a summary is asked to keep what bushi names, in a main session only', async () => {
  const bushi = fakeBushi(`echo '{"text":"KEEP"}'`)
  const h = await started(bushi, { parents: { s2: 's1' } })
  const summary = async (sessionID) => {
    const event = { sessionID, system: [{ type: 'text', text: 'THEIRS' }] }
    await h.hooks.compaction(event)
    return event.system
  }
  assert.deepEqual(await summary('s2'), [{ type: 'text', text: 'THEIRS' }])
  assert.equal(bushi.ran(), false)
  assert.deepEqual(await summary('s1'), [{ type: 'text', text: 'THEIRS' }, { type: 'text', text: 'KEEP' }])
  assert.equal(bushi.args(), 'hook --runtime opencode pre-compact')
  assert.deepEqual(bushi.asked(), { configDir: bushi.configDir, sessionID: 's1', cwd: '/repo' })
})

test('a bushi that cannot answer never stops a compaction, and the session is told once', async () => {
  for (const bushi of [{ bin: '/no/bushi', configDir: tempDir() }, fakeBushi('exit 3'), unrunnable()]) {
    const h = await started(bushi)
    h.ctx.session.synthetic = (message) => { h.told.push(message); return new Promise(() => {}) }
    for (let i = 0; i < 2; i++) {
      const event = { sessionID: 's1', system: [] }
      await h.hooks.compaction(event)
      assert.deepEqual(event.system, [])
    }
    assert.equal(h.told.length, 1)
    assert.equal(h.told[0].resume, false)
    assert.match(h.told[0].text, /read the branch's task document/)
  }
  const h = await started(fakeBushi('echo {}'))
  h.ctx.session.get = async () => { throw new Error('gone') }
  await h.hooks.compaction({ sessionID: 's1', system: [] })
})

test("a subagent's session, or one that cannot be looked up, is not announced", async () => {
  const bushi = fakeBushi('echo {}')
  const h = await started(bushi, { parents: { s2: 's1' } })
  assert.deepEqual(await step(h, 's2'), [])
  const get = h.ctx.session.get
  h.ctx.session.get = async () => { throw new Error('gone') }
  assert.deepEqual(await step(h), [])
  assert.equal(bushi.ran(), false)
  h.ctx.session.get = get
  await step(h)
  assert.equal(bushi.ran(), true)
})

test('a bushi that cannot announce the task never stops the step, and the session is told once', async () => {
  for (const bushi of [{ bin: '/no/bushi', configDir: tempDir() }, fakeBushi('exit 3'), fakeBushi('exec sleep 30'), unrunnable()]) {
    const h = await started(bushi)
    const [said, ...more] = await step(h)
    assert.match(said.text, /did not look for a task document/)
    assert.match(said.text, /bushi doctor --runtime opencode/)
    assert.ok(said.description)
    assert.deepEqual(more, [])
    assert.deepEqual(await step(h), [])
  }
})

const said = (text) => ({ type: 'assistant', content: [{ type: 'reasoning', text: 'HM' }, { type: 'text', text }, { type: 'text', text: 'Risk: none' }] })

// idle runs the hook as a session ends its turn and waits for what the plugin says after it.
async function idle(h, { sessionID = 's1', background = [] } = {}) {
  await h.hooks['experimental.idle']({ sessionID, background })
  const during = h.told.length
  await new Promise((resolve) => setTimeout(resolve, 700))
  return { during: h.told.splice(0, during), after: h.told.splice(0) }
}

test('a turn that ends is put to bushi with its last reply, and ends when bushi has nothing to say', async () => {
  const bushi = fakeBushi('echo {}')
  const h = await started(bushi, { history: { s1: [said('OLD'), said('DONE'), { type: 'synthetic' }] } })
  assert.deepEqual(await idle(h), { during: [], after: [] })
  assert.equal(bushi.args(), 'hook --runtime opencode stop')
  assert.deepEqual(bushi.asked(), { configDir: bushi.configDir, sessionID: 's1', cwd: '/repo', lastMessage: 'DONE\nRisk: none', stopActive: false })
})

test('a turn that ends with something missing goes on, and the next end says so', async () => {
  const bushi = fakeBushi(`echo '{"block":true,"reason":"DECLARE IT","notice":"SEEN"}'`)
  const h = await started(bushi, { history: { s1: [{ ...said('DONE'), ...reply({ input: 5, output: 9, reasoning: 9, cache: { read: 0, write: 0 } }) }] }, models: [{ providerID: 'p', id: 'm', limit: { context: 100 } }] })
  const { during, after } = await idle(h)
  assert.deepEqual(during.map(({ text, resume }) => [text, resume]), [['SEEN', false], ['DECLARE IT', undefined]])
  assert.ok(during.every(({ sessionID, description }) => sessionID === 's1' && description))
  assert.deepEqual(after, [])
  assert.deepEqual(bushi.asked().usage, { tokens: 5, limit: 100 })
  // An answer that would hold it again is not followed twice in a row.
  assert.deepEqual((await idle(h)).during, [])
  assert.equal(bushi.asked().stopActive, true)
  assert.equal((await idle(h)).during.length, 2)
  assert.equal(bushi.asked().stopActive, false)
})

test('a turn is checked anew after a prompt that came with the one before sent back and never ended', async () => {
  const bushi = fakeBushi(`echo '{"block":true,"reason":"DECLARE IT"}'`)
  const h = await started(bushi, { parents: { s2: 's1' }, history: { s1: [said('DONE')] } })
  assert.equal((await idle(h)).during.length, 1)
  // A subagent's prompt is not one to the session that was sent back.
  await h.hooks.prompt(typed({ sessionID: 's2' }))
  assert.equal((await idle(h)).during.length, 0)
  assert.equal((await idle(h)).during.length, 1)
  // An interrupted turn runs no idle hook, so only the prompt tells that the next end is another turn's.
  await h.hooks.prompt(typed())
  assert.equal((await idle(h)).during.length, 1)
  assert.equal(bushi.asked().stopActive, false)
})

test('a notice for the user comes once the turn has ended, so it starts no other', async () => {
  const h = await started(fakeBushi(`echo '{"notice":"SEEN"}'`), { history: { s1: [said('DONE')] } })
  assert.deepEqual(await idle(h), { during: [], after: [{ sessionID: 's1', description: 'SEEN', text: 'SEEN', resume: false }] })
})

test("a verifier's last reply is put to bushi once none of its own work is left", async () => {
  const bushi = fakeBushi('echo {}')
  const history = {}
  const h = await started(bushi, { parents: { s2: 's1' }, roles: { s2: 'bushi-verifier' }, history })
  await h.hooks.prompt(typed({ sessionID: 's2', prompt: { text: 'check it' } }))
  history.s2 = [{ type: 'assistant', content: [{ type: 'text', text: 'Verdict: pass' }] }]
  assert.equal(bushi.args(), 'hook --runtime opencode subagent-start')
  await idle(h, { sessionID: 's2', background: [{ kind: 'shell', sessionID: 's2' }] })
  assert.equal(bushi.args(), 'hook --runtime opencode subagent-start')
  await idle(h, { sessionID: 's2', background: [{ kind: 'shell', sessionID: 's3' }] })
  assert.equal(bushi.args(), 'hook --runtime opencode subagent-stop')
  assert.deepEqual(bushi.asked(), { configDir: bushi.configDir, sessionID: 's2', parentID: 's1', agent: 'bushi-verifier', cwd: '/repo', lastMessage: 'Verdict: pass' })
  assert.deepEqual(h.told, [])
})

test("a message to a verifier at work does not start it again, and one to a verifier at rest does", async () => {
  const at = (type, outcome) => ({ type, outcome, content: [] })
  const shell = [{ kind: 'shell', sessionID: 's2' }]
  for (const [why, history, background, starts] of [
    ['running', [at('user'), at('assistant')], undefined, false],
    ['told something while running', [at('user'), at('synthetic')], undefined, false],
    ['done', [at('assistant'), at('idle', 'succeeded')], [], true],
    ['done, then told something', [at('assistant'), at('idle', 'succeeded'), at('synthetic')], [], true],
    ['waiting for its own shell', [at('assistant'), at('idle', 'succeeded')], shell, false],
    ['interrupted', [at('assistant'), at('idle', 'interrupted')], undefined, true],
    ['interrupted after it waited', [at('assistant'), at('idle', 'interrupted')], shell, true],
  ]) {
    const bushi = fakeBushi('echo {}')
    const h = await started(bushi, { parents: { s2: 's1' }, roles: { s2: 'bushi-verifier' }, history: { s2: history } })
    if (background) await idle(h, { sessionID: 's2', background })
    const before = bushi.ran() ? bushi.args() : ''
    await h.hooks.prompt(typed({ sessionID: 's2' }))
    const after = bushi.ran() ? bushi.args() : ''
    assert.equal(after !== before && after.endsWith('subagent-start'), starts, why)
  }
})

test('several subagents bushi cannot answer about are reported to their parent once', async () => {
  const h = await started(fakeBushi('exit 3'), { parents: { s2: 's1', s3: 's1', s4: 's1', s5: 's1' }, roles: { s2: 'bushi-writer', s3: 'bushi-writer', s4: 'bushi-verifier', s5: 'bushi-verifier' } })
  for (const sessionID of ['s2', 's3']) await h.hooks.prompt(typed({ sessionID }))
  assert.equal(h.told.splice(0).length, 1)
  assert.equal((await idle(h, { sessionID: 's4' })).during.length, 1)
  assert.equal((await idle(h, { sessionID: 's5' })).during.length, 0)
})

test('a launch that continues a child names the agent the child is', async () => {
  const bushi = fakeBushi('echo {}')
  const h = await started(bushi, { parents: { s2: 's1' }, roles: { s2: 'bushi-explorer' } })
  const input = { agent: 'bushi-writer', description: 'x', prompt: 'build', sessionID: 's2' }
  await h.hooks['execute.before'](shellCall({ tool: 'subagent', input }))
  assert.equal(bushi.asked().childAgent, 'bushi-explorer')
  assert.deepEqual(bushi.asked().input, input)
})

test("a bushi that cannot answer never holds a verifier's end, and its parent is told once", async () => {
  const h = await started(fakeBushi('exit 3'), { parents: { s2: 's1' }, roles: { s2: 'bushi-verifier' } })
  const { during: [told] } = await idle(h, { sessionID: 's2' })
  assert.equal(told.sessionID, 's1')
  assert.equal(told.resume, false)
  assert.match(told.text, /did not record/)
  assert.match(told.text, /bushi doctor --runtime opencode/)
  assert.deepEqual(await idle(h, { sessionID: 's2' }), { during: [], after: [] })
})

test("a subagent's turn, or one that waits for the session's own subagent, is not checked", async () => {
  const bushi = fakeBushi('echo {}')
  const h = await started(bushi, { parents: { s2: 's1' }, history: { s1: [said('DONE')], s2: [said('DONE')] } })
  await idle(h, { sessionID: 's2' })
  await idle(h, { background: [{ kind: 'subagent', sessionID: 's1' }] })
  assert.equal(bushi.ran(), false)
  await idle(h, { background: [{ kind: 'shell', sessionID: 's1' }, { kind: 'subagent', sessionID: 's2' }] })
  assert.equal(bushi.ran(), true)
  assert.equal(bushi.asked().commandRunning, true)
  await idle(h, { background: [{ kind: 'shell', sessionID: 's2' }] })
  assert.equal('commandRunning' in bushi.asked(), false)
})

test('a bushi that cannot answer never holds the end of a turn, and the session is told once', async () => {
  for (const bushi of [{ bin: '/no/bushi', configDir: tempDir() }, fakeBushi('exit 3'), unrunnable()]) {
    const h = await started(bushi, { history: { s1: [said('DONE')] } })
    const { during, after } = await idle(h)
    assert.deepEqual(during, [])
    assert.equal(after.length, 1)
    assert.match(after[0].text, /did not check the end of a turn/)
    assert.match(after[0].text, /bushi doctor --runtime opencode/)
    assert.deepEqual(await idle(h), { during: [], after: [] })
  }
  const h = await started(fakeBushi(`echo '{"block":true,"reason":"X"}'`), { history: { s1: [said('DONE')] } })
  h.ctx.session.synthetic = () => { throw new Error('closed') }
  await idle(h)
  h.ctx.session.context = async () => { throw new Error('gone') }
  await idle(h)
})

test('an OpenCode without the prompt hook keeps the guards and has no start on record', async () => {
  const configDir = tempDir()
  const h = host()
  h.ctx.session.hook = undefined
  await (await load({ configDir })).setup(h.ctx)
  assert.ok(h.hooks['execute.before'])
  assert.equal(fs.existsSync(path.join(configDir, 'bushi', 'plugin-started.json')), false)
})

test('a complete start is recorded with what was started', async () => {
  const configDir = tempDir()
  const marker = path.join(configDir, 'bushi', 'plugin-started.json')
  await (await load({ configDir })).setup(host().ctx)
  const digest = createHash('sha256').update(fs.readFileSync(source)).digest('hex')
  assert.deepEqual(JSON.parse(fs.readFileSync(marker, 'utf8')), { plugin: digest, opencode: '2.6.7' })
  assert.deepEqual(fs.readdirSync(path.dirname(marker)), ['plugin-started.json'])
})

test('when the rest of the plugin fails the guard stays and the start is not on record', async () => {
  const fails = () => { throw new Error('changed API') }
  for (const broken of [
    { agent: { transform: async () => fails() } },
    { agent: { transform: async (change) => change({ get: fails }) } },
    { mcp: { transform: async (change) => change({ list: fails }) } },
  ]) {
    const configDir = tempDir()
    const plugin = await load({ configDir, docs })
    await plugin.setup(host().ctx)
    const h = host()
    await plugin.setup({ ...h.ctx, ...broken })
    assert.ok(h.hooks['execute.before'])
    assert.equal(fs.existsSync(path.join(configDir, 'bushi', 'plugin-started.json')), false)
  }
})

suite('the plugin', { concurrency: 8 }, () => {
  for (const [name, run] of together) alone(name, run)
})
