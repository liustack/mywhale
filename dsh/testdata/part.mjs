// Plays dsh for our own part of it: loads the file named first, calls its hooks the
// way dsh does for one program, and prints what was asked and what became of each step.
//
//   node part.mjs <computer.mjs> <answers as JSON: {"question": "Yes"}> <steps as JSON>
import { pathToFileURL } from 'node:url'

const part = await import(pathToFileURL(process.argv[2]))
const answers = JSON.parse(process.argv[3])
const programs = JSON.parse(process.argv[4])
const asked = []
const hooks = {}
part.apply({
  on: (event, hook) => { hooks[event] = hook },
  userQuestions: {
    ask: async ({ questions: [q] }) => {
      asked.push({ question: q.question, detail: JSON.parse(q.detail) })
      const said = answers[q.question]
      if (said === undefined) throw new Error('nobody answered')
      return { answers: [{ id: q.id, ...typeof said === 'string' ? { selected: [said] } : said }] }
    },
  },
})
const agent = {}
const went = []
for (const [n, steps] of programs.entries()) {
  const call = `call-${n}`
  const run = async (name, args, value, at) => {
    const exec = { agent, name, arguments: args, rootCallId: call }
    let ran = false
    let out
    try { out = await hooks['tools/pre-execute'](exec, () => { ran = true }) }
    catch (error) { out = { reason: String(error) } }
    if (ran && name === 'cua') await hooks['tools/post-execute'](exec, { value }, () => {})
    if (name === 'cua') went[at] = ran ? 'done' : out.reason
    return ran
  }
  if (!await run('cua_run_code', {})) continue
  const first = went.length
  went.length += steps.length
  await Promise.all(steps.map((params, i) => params.selector
    ? run('cua', { method: 'getApp', params }, { appHandle: params.selector, name: params.selector, bundleId: `com.example.${params.selector}` }, first + i)
    : run('cua', { method: params.method, params }, {}, first + i)))
  await hooks['tools/post-execute']({ agent, name: 'cua_run_code', rootCallId: call }, {}, () => {})
}
console.log(JSON.stringify({ asked, went }))
