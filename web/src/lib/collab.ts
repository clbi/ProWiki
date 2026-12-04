import * as awarenessProtocol from 'y-protocols/awareness'
import * as Y from 'yjs'

/** Message types; the first byte of each WebSocket message (see internal/collab). */
export const Msg = {
  update: 0x01,
  awareness: 0x02,
  snapshot: 0x03,
  saved: 0x04,
  hello: 0x05,
  init: 0x10,
  synced: 0x11,
  compact: 0x12,
  left: 0x13,
  seed: 0x14,
} as const

export type CollabStatus = 'connecting' | 'synced' | 'offline' | 'failed'

export type CollabUser = { id: string; name: string; color: string }

type Events = {
  status: (s: CollabStatus) => void
  /** This editor should fill the empty shared document from the saved page. */
  seed: () => void
  /** Someone else saved the page. */
  saved: (version: number, by: string) => void
}

const enc = new TextEncoder()
const dec = new TextDecoder()

function frame(type: number, body: Uint8Array): Uint8Array<ArrayBuffer> {
  const out = new Uint8Array(body.length + 1)
  out[0] = type
  out.set(body, 1)
  return out
}

const palette = ['#2563eb', '#db2777', '#059669', '#d97706', '#7c3aed', '#dc2626', '#0891b2', '#65a30d']

/** A stable colour for a user's caret. */
export function colorFor(id: string): string {
  let h = 0
  for (const c of id) h = (h * 31 + c.charCodeAt(0)) | 0
  return palette[Math.abs(h) % palette.length]
}

export function collabURL(pageId: string, loc: Location = window.location): string {
  const proto = loc.protocol === 'https:' ? 'wss:' : 'ws:'
  return `${proto}//${loc.host}/api/v1/pages/${pageId}/collab`
}

/**
 * Connects a Yjs document to the page's room on the server. The server only
 * relays and replays updates; saving still goes through the page API.
 */
export class CollabProvider {
  readonly doc = new Y.Doc()
  readonly awareness = new awarenessProtocol.Awareness(this.doc)
  status: CollabStatus = 'connecting'
  private ws: WebSocket | null = null
  private listeners: { [K in keyof Events]: Set<Events[K]> } = { status: new Set(), seed: new Set(), saved: new Set() }
  private everSynced = false
  private retry = 0
  private timer: ReturnType<typeof setTimeout> | undefined
  private destroyed = false
  private readonly url: string
  private readonly makeSocket: (url: string) => WebSocket

  constructor(url: string, user: CollabUser, makeSocket: (url: string) => WebSocket = (u) => new WebSocket(u)) {
    this.url = url
    this.makeSocket = makeSocket
    this.awareness.setLocalStateField('user', user)
    this.doc.on('update', this.onDocUpdate)
    this.awareness.on('update', this.onAwarenessUpdate)
    this.connect()
  }

  on<K extends keyof Events>(event: K, fn: Events[K]): () => void {
    this.listeners[event].add(fn)
    return () => this.listeners[event].delete(fn)
  }

  /** Tells the others that the page was saved, so they save on top of it. */
  sendSaved(version: number) {
    this.send(frame(Msg.saved, enc.encode(JSON.stringify({ version }))))
  }

  /** The other people in the room. */
  peers(): CollabUser[] {
    const out: CollabUser[] = []
    this.awareness.getStates().forEach((s, id) => {
      if (id !== this.doc.clientID && s.user) out.push(s.user as CollabUser)
    })
    return out
  }

  destroy() {
    this.destroyed = true
    clearTimeout(this.timer)
    awarenessProtocol.removeAwarenessStates(this.awareness, [this.doc.clientID], 'local')
    this.doc.off('update', this.onDocUpdate)
    this.awareness.off('update', this.onAwarenessUpdate)
    this.ws?.close()
    this.ws = null
    this.awareness.destroy()
    this.doc.destroy()
  }

  private setStatus(s: CollabStatus) {
    this.status = s
    this.listeners.status.forEach((fn) => fn(s))
  }

  private connect() {
    if (this.destroyed) return
    const ws = this.makeSocket(this.url)
    ws.binaryType = 'arraybuffer'
    this.ws = ws
    ws.onopen = () => {
      this.send(frame(Msg.hello, enc.encode(JSON.stringify({ clientId: this.doc.clientID }))))
      this.send(frame(Msg.awareness, awarenessProtocol.encodeAwarenessUpdate(this.awareness, [this.doc.clientID])))
    }
    ws.onmessage = (e) => this.receive(new Uint8Array(e.data as ArrayBuffer))
    ws.onclose = () => {
      if (this.ws !== ws || this.destroyed) return
      this.ws = null
      // Drop everyone else's cursors; they come back on reconnect.
      const others = [...this.awareness.getStates().keys()].filter((id) => id !== this.doc.clientID)
      awarenessProtocol.removeAwarenessStates(this.awareness, others, this)
      if (!this.everSynced) {
        this.setStatus('failed')
        return
      }
      this.setStatus('offline')
      this.retry = Math.min(this.retry + 1, 6)
      this.timer = setTimeout(() => this.connect(), 500 * 2 ** this.retry)
    }
  }

  private send(msg: Uint8Array<ArrayBuffer>) {
    if (this.ws?.readyState === WebSocket.OPEN) this.ws.send(msg)
  }

  private isEmpty() {
    return this.doc.getXmlFragment('default').length === 0 && this.doc.getText('title').length === 0
  }

  private receive(msg: Uint8Array) {
    const body = msg.subarray(1)
    switch (msg[0]) {
      case Msg.init: {
        const init = JSON.parse(dec.decode(body)) as { seed: boolean }
        // Reconnecting with edits: share them, since the room may have been
        // emptied while we were away.
        if (!this.isEmpty()) this.send(frame(Msg.update, Y.encodeStateAsUpdate(this.doc)))
        else if (init.seed) this.pendingSeed = true
        break
      }
      case Msg.update:
        Y.applyUpdate(this.doc, body, this)
        break
      case Msg.synced:
        this.everSynced = true
        this.retry = 0
        this.setStatus('synced')
        if (this.pendingSeed) {
          this.pendingSeed = false
          this.requestSeed()
        }
        break
      case Msg.seed:
        if (this.isEmpty()) this.requestSeed()
        break
      case Msg.awareness:
        awarenessProtocol.applyAwarenessUpdate(this.awareness, body, this)
        break
      case Msg.left: {
        const { clientId } = JSON.parse(dec.decode(body)) as { clientId: number }
        awarenessProtocol.removeAwarenessStates(this.awareness, [clientId], this)
        break
      }
      case Msg.compact: {
        const upTo = body.subarray(0, 4)
        const state = Y.encodeStateAsUpdate(this.doc)
        const out = new Uint8Array(4 + state.length)
        out.set(upTo)
        out.set(state, 4)
        this.send(frame(Msg.snapshot, out))
        break
      }
      case Msg.saved: {
        const s = JSON.parse(dec.decode(body)) as { version: number; by: string }
        this.listeners.saved.forEach((fn) => fn(s.version, s.by))
        break
      }
    }
  }

  private pendingSeed = false
  private wantSeed = false

  private requestSeed() {
    this.wantSeed = true
    this.listeners.seed.forEach((fn) => fn())
  }

  /** True once if this editor should fill the shared document from the saved page. */
  takeSeed(): boolean {
    const w = this.wantSeed && this.isEmpty()
    this.wantSeed = false
    return w
  }

  private onDocUpdate = (update: Uint8Array, origin: unknown) => {
    if (origin !== this) this.send(frame(Msg.update, update))
  }

  private onAwarenessUpdate = ({ added, updated, removed }: { added: number[]; updated: number[]; removed: number[] }, origin: unknown) => {
    if (origin === this) return
    const changed = [...added, ...updated, ...removed]
    this.send(frame(Msg.awareness, awarenessProtocol.encodeAwarenessUpdate(this.awareness, changed)))
  }
}

/** Applies a new value to a Y.Text with one delete and one insert around the changed middle. */
export function setText(text: Y.Text, next: string) {
  const prev = text.toString()
  if (prev === next) return
  let start = 0
  while (start < prev.length && start < next.length && prev[start] === next[start]) start++
  let end = 0
  while (end < prev.length - start && end < next.length - start && prev[prev.length - 1 - end] === next[next.length - 1 - end]) end++
  text.doc!.transact(() => {
    text.delete(start, prev.length - start - end)
    text.insert(start, next.slice(start, next.length - end))
  })
}
