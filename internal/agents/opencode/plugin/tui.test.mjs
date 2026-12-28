import assert from 'node:assert/strict'
import { mock, test } from 'node:test'
import plugin from './tui.js'

// screen is the part of OpenCode's TUI context the plugin uses. running holds the tool calls at work in session s1.
function screen({ running = [], parentID, background = async () => {} } = {}) {
  const listeners = new Set()
  const moved = []
  const s = {
    running,
    moved,
    listeners,
    send: (type, data) => listeners.forEach((run) => run({ details: { type, data: { sessionID: 's1', inboxID: 'm1', ...data } } })),
    type: (delivery = 'steer', item = {}) => s.send('session.inbox.enqueued', { item: { type: 'user', payload: { text: 'hi' }, delivery, ...item } }),
    context: {
      data: {
        listen: (run) => {
          listeners.add(run)
          return () => listeners.delete(run)
        },
        session: {
          get: (id) => (id === 's1' ? { id, parentID } : undefined),
          message: {
            list: () => [
              { type: 'user', text: 'go' },
              { type: 'assistant', content: [{ type: 'text', text: 'ok' }, ...s.running] },
              { type: 'user', text: 'hi' },
            ],
          },
        },
      },
      client: { session: { background: async ({ sessionID }) => { moved.push(sessionID); return background() } } },
    },
  }
  return s
}

const call = (command, { name = 'shell', status = 'running' } = {}) => ({ type: 'tool', name, state: { status, input: name === 'execute' ? { code: command } : { command } } })

// on runs check over a started plugin with a clock it moves by hand.
async function on(s, check) {
  mock.timers.enable({ apis: ['setInterval'] })
  try {
    const stop = plugin.setup(s.context)
    await check((ms) => mock.timers.tick(ms))
    stop()
  } finally {
    mock.timers.reset()
  }
}

test('a message sent while a command runs moves it to the background at once', async () => {
  for (const name of ['shell', 'execute']) {
    const s = screen({ running: [call('scripts/test.sh', { name })] })
    await on(s, () => {
      s.type()
      assert.deepEqual(s.moved, ['s1'], name)
    })
  }
})

test('nothing moves without a message that waits for the command', async () => {
  const work = [call('scripts/test.sh')]
  for (const [why, s, act] of [
    ['no message', screen({ running: work }), () => {}],
    ['a queued one', screen({ running: work }), (s) => s.type('queue')],
    ['a notice', screen({ running: work }), (s) => s.type('steer', { type: 'synthetic' })],
    ["another session's", screen({ running: work }), (s) => s.type('steer', { payload: { metadata: { sessionOrigin: 's9' } } })],
    ["a subagent's session", screen({ running: work, parentID: 's0' }), (s) => s.type()],
    ['a finished command', screen({ running: [call('ls', { status: 'completed' })] }), (s) => s.type()],
    ['a tool that is no command', screen({ running: [call('', { name: 'read' })] }), (s) => s.type()],
  ]) {
    await on(s, (tick) => {
      act(s)
      tick(2000)
      assert.deepEqual(s.moved, [], why)
    })
  }
})

test('a command that makes a commit stays, and so does what runs beside it', async () => {
  for (const command of [
    'git commit -m "feat: x"',
    'cd /r && git -C "/a; b" commit -qm x; scripts/test.sh',
    'git merge main', 'git rebase main', 'git cherry-pick abc', 'git revert abc', 'git am < p', 'git pull',
    "bash -c 'git commit -m x'",
  ]) {
    const s = screen({ running: [call('scripts/test.sh'), call(command)] })
    await on(s, (tick) => {
      s.type()
      tick(1000)
      assert.deepEqual(s.moved, [], command)
      s.running = [call('scripts/test.sh'), call(command, { status: 'completed' })]
      tick(500)
      assert.deepEqual(s.moved, ['s1'], command)
    })
  }
  const code = screen({ running: [call('await tools.shell({ command: "git commit -m x" })', { name: 'execute' })] })
  await on(code, () => {
    code.type()
    assert.deepEqual(code.moved, [])
  })
})

test('a command that only reads or sends commits moves', async () => {
  for (const command of ['git push && gh run watch 1', 'git log | grep commit', 'git merge-base a b', 'echo commit']) {
    const s = screen({ running: [call(command)] })
    await on(s, () => {
      s.type()
      assert.deepEqual(s.moved, ['s1'], command)
    })
  }
})

test('a command that starts after the message was sent moves too', async () => {
  const s = screen()
  await on(s, (tick) => {
    s.type()
    tick(1000)
    assert.deepEqual(s.moved, [])
    s.running = [call('scripts/test.sh')]
    tick(500)
    assert.deepEqual(s.moved, ['s1'])
  })
})

test('a message stops counting once it is delivered or cancelled, and starts once it no longer queues', async () => {
  for (const end of ['session.inbox.delivered', 'session.inbox.cancelled']) {
    const s = screen()
    await on(s, (tick) => {
      s.type()
      s.send(end)
      s.running = [call('scripts/test.sh')]
      tick(2000)
      assert.deepEqual(s.moved, [], end)
    })
  }
  const s = screen({ running: [call('scripts/test.sh')] })
  await on(s, () => {
    s.type('queue')
    s.send('session.inbox.delivery.changed', { delivery: 'steer' })
    assert.deepEqual(s.moved, ['s1'])
  })
})

test('an error never leaves the plugin, and nothing runs after it stops', async () => {
  const s = screen({ running: [call('scripts/test.sh')], background: () => Promise.reject(new Error('gone')) })
  await on(s, async () => {
    s.type()
    await Promise.resolve()
  })
  assert.equal(s.listeners.size, 0)
  const broken = screen()
  broken.context.data.session.message.list = () => { throw new Error('changed') }
  await on(broken, () => assert.doesNotThrow(() => broken.type()))
})
