// The part of dsh that asks mywhale before a whale controls the computer. dsh
// itself asks about an application once in a conversation and remembers the answer.
// This asks before each program that controls the computer, again about each
// application such a program does something in, and once more before the program uses
// the user's own mouse and keyboard, about which dsh too asks once in a conversation.
// What mywhale says goes: nothing is decided here. Without a clear yes nothing happens.
//
// dsh/request.go reads the questions. dsh/config.go puts this into the patch.

export const name = 'mywhale-computer'
export const inject = ['tools', 'userQuestions']

const PROGRAM = 'cua_run_code'
const STEP = 'cua'

export function apply(ctx) {
  // By agent: what its applications are, by handle, and the programs that may run,
  // each with what was said about the applications in it and about the mouse.
  const agents = new WeakMap()
  const stateOf = (agent) => {
    if (!agents.has(agent)) agents.set(agent, { apps: new Map(), programs: new Map() })
    return agents.get(agent)
  }

  const ask = async (exec, question, subject, detail) => {
    const answer = await ctx.userQuestions.ask({
      agent: exec.agent,
      signal: exec.signal,
      questions: [{
        id: name,
        question,
        detail: JSON.stringify(detail),
        options: [{ label: 'Yes' }, { label: 'No' }],
        intent: { kind: 'approval', approve: 'Yes', reject: 'No', subject: { name: subject } },
      }],
    })
    const [said, more] = answer.answers
    return more === undefined && said?.id === name && said.custom === undefined
      && said.selected.length === 1 && said.selected[0] === 'Yes'
  }

  const deny = (what) => ({
    kind: 'deny',
    reason: `${what} Do not try again by yourself, and do not get there in another way. Tell the user.`,
  })

  // Before every step with their own mouse and keyboard the helper waits until the
  // user leaves both alone. That is of no use to them while something is held down.
  const holds = (params) => params.direction === 'down' || params.holdMs > 0

  ctx.on('tools/pre-execute', async (exec, next) => {
    if (exec.name !== PROGRAM && exec.name !== STEP) return next()
    if (exec.agent === undefined) return deny('Nobody can be asked whether this may control the computer.')
    const state = stateOf(exec.agent)
    const call = exec.rootCallId

    if (exec.name === PROGRAM) {
      if (!await ask(exec, 'Control the computer?', 'the computer', { call })) {
        return deny('MyWhale did not let this begin, so nothing was done.')
      }
      state.programs.set(call, { apps: new Map(), mouse: undefined })
      return next()
    }

    const said = state.programs.get(call)
    if (said === undefined) return deny('This may not control the computer.')
    const params = exec.arguments?.params ?? {}
    const handle = params.appHandle
    if (handle === undefined) return next()
    const app = state.apps.get(handle)
    if (app === undefined) return deny('It is not known which application this is. Select it with getApp first.')
    const about = { call, app: app.name, bundle: app.bundleId ?? '' }
    if (!said.apps.has(handle)) said.apps.set(handle, ask(exec, `Operate ${app.name}?`, app.name, about))
    if (!await said.apps.get(handle)) return deny(`The user does not allow ${app.name}.`)
    if (params.useSystemInput !== true) return next()
    if (holds(params)) {
      return { kind: 'deny', reason: 'Nothing can be kept pressed with useSystemInput, so that the user can take over at any time. Use click without holdMs, drag or pressKey.' }
    }
    said.mouse ??= ask(exec, "Use the user's own mouse and keyboard?", app.name, { ...about, pointer: true })
    if (!await said.mouse) {
      return { kind: 'deny', reason: 'The user does not let you use their own mouse and keyboard. Go on in the background where that works. Do not ask again by yourself: tell the user what is left.' }
    }
    return next()
  })

  ctx.on('tools/post-execute', async (exec, result, next) => {
    if (exec.agent !== undefined) {
      const state = stateOf(exec.agent)
      if (exec.name === PROGRAM) state.programs.delete(exec.rootCallId)
      if (exec.name === STEP && exec.arguments?.method === 'getApp' && !result.isError) {
        const { appHandle, name: called, bundleId } = result.value
        state.apps.set(appHandle, { name: called, bundleId })
      }
    }
    return next()
  })
}
