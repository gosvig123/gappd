import assert from 'node:assert/strict'
import * as childProcess from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import test, { type TestContext } from 'node:test'
import * as timers from 'node:timers/promises'
// @ts-ignore Node type stripping requires explicit TypeScript extension.
import { AI_APPS } from '../shared/ai-apps.ts'
// @ts-ignore Node type stripping requires explicit TypeScript extension.
import { loadSourceModule } from './source-module-test-helper.ts'

// Real processes: each fake CLI is a script in its own temporary home, never the installed one.
const HANG = 'while :; do sleep 0.1; done'
const OLD_ENTRY = { command: '/old/gappd', args: ['mcp'] }

function setup(t: TestContext) {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'gappd-ai-apps-'))
  const file = (name: string) => path.join(home, name)
  const started: number[] = []
  t.after(() => {
    for (const pid of started) if (alive(pid)) process.kill(pid, 'SIGKILL')
    fs.rmSync(home, { recursive: true, force: true })
  })
  const globals = { process, Error, AbortController, setTimeout, clearTimeout }
  const commands = loadSourceModule(new URL('./cli-command.ts', import.meta.url), { 'node:child_process': childProcess, 'node:timers/promises': timers }, globals)
  const apps = loadSourceModule(new URL('./ai-apps.ts', import.meta.url), {
    'node:fs': { default: fs }, 'node:os': { default: os }, 'node:path': { default: path },
    '../shared/ai-apps': { AI_APPS },
    './ai-provider': { findAgents: async () => [{ agent: 'claude_code', executable: file('claude') }, { agent: 'codex_exec', executable: file('codex') }] },
    './cli-command': commands,
    './native-runtime': { childEnv: (env: NodeJS.ProcessEnv) => ({ ...process.env, ...env }), resolveGappdBinary: () => '/new/gappd' },
    './selected-fixture-profile': { selectedFixtureBackendEnv: () => ({ HOME: home }) },
  }, globals)
  const script = (name: string, body: string) => {
    fs.writeFileSync(file(name), `#!/bin/sh\ncd "$(dirname "$0")"\necho "$2" >> calls\n${body}\n`, { mode: 0o755 })
    return file(name)
  }
  script('codex', 'echo "No MCP server named gappd" >&2; exit 1')
  const pids = async (...names: string[]) => {
    const found = await Promise.all(names.map(async (name) => {
      for (;;) {
        const pid = fs.existsSync(file(name)) ? Number(fs.readFileSync(file(name), 'utf8')) : 0
        if (pid > 0) return pid
        await timers.setTimeout(10)
      }
    }))
    started.push(...found)
    return found
  }
  const config = file('.claude.json')
  return {
    apps, commands, script, pids,
    calls: () => fs.existsSync(file('calls')) ? fs.readFileSync(file('calls'), 'utf8').trim().split('\n') : [],
    writeEntry: (entry: unknown) => fs.writeFileSync(config, JSON.stringify({ other: 1, mcpServers: { linear: {}, gappd: entry } })),
    readConfig: () => JSON.parse(fs.readFileSync(config, 'utf8')),
  }
}

/** A fake `claude mcp` that changes .claude.json like the real one; `hang` names the step that never ends. */
function fakeClaude(hang: string, before = ''): string {
  const edit = (code: string) => `"${process.execPath}" -e 'const fs=require("fs");const c=JSON.parse(fs.readFileSync(".claude.json"));const s=c.mcpServers;${code};fs.writeFileSync(".claude.json",JSON.stringify(c))' "$@"`
  return `${before}
case "$2" in
  remove) ${edit('delete s.gappd')};;
  add) [ "${hang}" = add ] || ${edit('s.gappd={command:"/new/gappd",args:["mcp"]}')};;
  add-json) ${edit('if(s.gappd)process.exit(1);s.gappd=JSON.parse(process.argv.at(-1))')};;
esac
if [ "$2" = "${hang}" ]; then echo $$ > cli.pid; ${HANG}; fi`
}

/** A CLI that ignores SIGTERM and has a helper that ignores it too. */
const STUBBORN = `trap '' TERM
/bin/sh -c 'trap "" TERM; echo $$ > helper.pid; ${HANG}' &
echo $$ > cli.pid
${HANG}`

function alive(pid: number): boolean {
  try { return process.kill(pid, 0) } catch { return false }
}

/** SIGKILL is sent before the promise settles; the system needs a moment to remove the process. */
async function gone(pids: number[]): Promise<boolean> {
  for (let tries = 0; tries < 50 && pids.some(alive); tries++) await timers.setTimeout(10)
  return !pids.some(alive)
}

async function settles(work: Promise<unknown>): Promise<boolean> {
  return Promise.race([work.then(() => true, () => true), timers.setTimeout(100, false)])
}

test('quit ends a hung check and its helper, starts no other, and shows no failure', { timeout: 15_000 }, async (t) => {
  const { apps, commands, script, pids, calls } = setup(t)
  script('codex', STUBBORN)
  const shown = commands.unlessQuitting(apps.aiAppStatuses())
  const processes = await pids('cli.pid', 'helper.pid')
  const start = Date.now()
  const stopped = commands.stopCliCommands()
  const late = commands.unlessQuitting(apps.disconnectAIApp('codex'))
  await stopped
  assert.ok(Date.now() - start < 3_000, `quit took ${Date.now() - start} ms`)
  assert.ok(await gone(processes))
  assert.deepEqual(calls(), ['get'])
  assert.equal(await settles(shown), false)
  assert.equal(await settles(late), false)
})

test('quit does not wait when nothing runs or the command stops at once', { timeout: 15_000 }, async (t) => {
  const idle = setup(t)
  await idle.commands.stopCliCommands()
  const { apps, commands, script, pids } = setup(t)
  script('codex', `echo $$ > cli.pid; ${HANG}`)
  void apps.aiAppStatuses()
  const processes = await pids('cli.pid')
  const start = Date.now()
  await commands.stopCliCommands()
  assert.ok(Date.now() - start < 1_000, `quit took ${Date.now() - start} ms`)
  assert.ok(await gone(processes))
})

test('the time limit ends a hung command and its helper, and is a failure', { timeout: 15_000 }, async (t) => {
  const { commands, script, pids } = setup(t)
  const work = commands.unlessQuitting(commands.runCliCommand(script('codex', STUBBORN), ['mcp', 'get'], { env: process.env, timeoutMs: 500 }))
  const failed = assert.rejects(work, { message: 'no answer after 0.5 seconds' })
  const processes = await pids('cli.pid', 'helper.pid')
  await failed
  assert.ok(await gone(processes))
})

test('a command that ends returns its output and leaves no helper', { timeout: 15_000 }, async (t) => {
  const { commands, script, pids } = setup(t)
  const codex = script('codex', `/bin/sh -c 'echo $$ > helper.pid; ${HANG}' &\nwhile [ ! -s helper.pid ]; do sleep 0.02; done\necho done`)
  assert.equal(await commands.runCliCommand(codex, ['mcp', 'get'], { env: process.env, timeoutMs: 10_000 }), 'done\n')
  assert.ok(await gone(await pids('helper.pid')))
})

test('a failed command reports its error text, and a missing one its cause', { timeout: 15_000 }, async (t) => {
  const { apps, commands, script } = setup(t)
  assert.equal((await apps.aiAppStatuses()).find((app: { id: string }) => app.id === 'codex').state, 'off')
  script('codex', 'echo "config.toml is broken" >&2; exit 1')
  await assert.rejects(apps.disconnectAIApp('codex'), { message: 'codex mcp remove failed: config.toml is broken. Try again, or run it in Terminal to see the cause.' })
  await assert.rejects(commands.runCliCommand('/missing/codex', [], { env: process.env, timeoutMs: 1_000 }), { code: 'ENOENT' })
})

test('connect replaces an old Claude Code entry and keeps the rest', { timeout: 15_000 }, async (t) => {
  const { apps, script, writeEntry, readConfig, calls } = setup(t)
  script('claude', fakeClaude('none'))
  writeEntry(OLD_ENTRY)
  await apps.connectAIApp('claude_code')
  assert.deepEqual(readConfig(), { other: 1, mcpServers: { linear: {}, gappd: { command: '/new/gappd', args: ['mcp'] } } })
  assert.deepEqual(calls(), ['remove', 'add', 'get'])
})

for (const step of ['remove', 'add']) {
  test(`quit during the ${step} step of a Claude Code update puts the old entry back`, { timeout: 15_000 }, async (t) => {
    const { apps, commands, script, pids, writeEntry, readConfig, calls } = setup(t)
    script('claude', fakeClaude(step))
    writeEntry(OLD_ENTRY)
    const shown = commands.unlessQuitting(apps.connectAIApp('claude_code'))
    const processes = await pids('cli.pid')
    await commands.stopCliCommands()
    assert.ok(await gone(processes))
    assert.deepEqual(readConfig(), { other: 1, mcpServers: { linear: {}, gappd: OLD_ENTRY } })
    assert.equal(calls().at(-1), 'add-json')
    assert.equal(await settles(shown), false)
  })
}

test('quit stays short when the update and its restore both ignore SIGTERM', { timeout: 15_000 }, async (t) => {
  const { apps, commands, script, pids, writeEntry } = setup(t)
  script('claude', fakeClaude('add', `[ "$2" = remove ] || trap '' TERM
[ "$2" = add-json ] && { echo $$ > restore.pid; ${HANG}; }`))
  writeEntry(OLD_ENTRY)
  void apps.connectAIApp('claude_code').catch(() => undefined)
  const processes = await pids('cli.pid')
  const start = Date.now()
  await commands.stopCliCommands()
  // About 4.5 s; with the full 2 s kill grace for the restore too, it was 6 s.
  assert.ok(Date.now() - start < 5_500, `quit took ${Date.now() - start} ms`)
  assert.ok(await gone([...processes, ...await pids('restore.pid')]))
})
