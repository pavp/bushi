import assert from 'node:assert/strict'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { test } from 'node:test'
import { pathToFileURL } from 'node:url'

const source = new URL('./index.js', import.meta.url)

// load installs the plugin as Bushi does, with its files beside it, and imports it from there.
async function load(settings = {}) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'plugin-'))
  fs.copyFileSync(source, path.join(dir, 'index.mjs'))
  fs.writeFileSync(path.join(dir, 'instructions.md'), 'BUSHI RULES')
  fs.writeFileSync(path.join(dir, 'settings.json'), JSON.stringify(settings))
  return (await import(pathToFileURL(path.join(dir, 'index.mjs')))).default
}

// host is the part of OpenCode's plugin context the plugin uses, over plain maps.
function host({ agents = {}, servers = {} } = {}) {
  const editor = (items) => ({
    get: (id) => items[id],
    list: () => Object.entries(items),
    set: (id, value) => { items[id] = value },
    update: (id, change) => change((items[id] ??= {})),
  })
  return {
    agents,
    servers,
    ctx: {
      agent: { transform: async (change) => change(editor(agents)) },
      mcp: { transform: async (change) => change(editor(servers)) },
    },
  }
}

const docs = { name: 'context7', url: 'https://docs.example/mcp' }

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
