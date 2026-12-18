import { createApp } from 'vue'
import App from './App.vue'
import {
  PickDirectory,
  Request,
} from '../bindings/github.com/realli07kkk/tokquill/internal/desktop/bridge'
import type { Backend } from './data'
let seq = 0
const api: Backend = {
  pick: PickDirectory,
  async call(op, opts, signal) {
    const id = String(++seq)
    const pending = Request(id, {
      operation: op,
      agent_id: '',
      root_id: '',
      roots: null,
      path: '',
      fingerprint: '',
      interval: 0,
      digest: '',
      replay: false,
      allow_shared_root: false,
      filter: {
        from: '',
        to: '',
        agent: '',
        model: '',
        project: '',
        group_by: '',
        cursor: '',
        limit: 0,
      },
      ...opts,
    })
    const raw = await (signal ? pending.cancelOn(signal) : pending)
    const reply = JSON.parse(raw)
    if (reply.request_id !== id || reply.operation !== op || reply.workspace_generation !== '1')
      throw new Error()
    if (!reply.ok) throw reply.error
    return reply.data
  },
}
createApp(App, { api }).mount('#app')
