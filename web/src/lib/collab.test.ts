import { describe, expect, it } from 'vitest'
import * as Y from 'yjs'
import { CollabProvider, Msg, setText } from './collab'

class FakeSocket {
  static OPEN = 1
  readyState = 0
  binaryType = ''
  sent: Uint8Array[] = []
  onopen: (() => void) | null = null
  onmessage: ((e: { data: ArrayBuffer }) => void) | null = null
  onclose: (() => void) | null = null
  send(m: Uint8Array) {
    this.sent.push(m)
  }
  close() {}
  open() {
    this.readyState = 1
    this.onopen?.()
  }
  receive(type: number, body: Uint8Array = new Uint8Array()) {
    const m = new Uint8Array(body.length + 1)
    m[0] = type
    m.set(body, 1)
    this.onmessage?.({ data: m.buffer })
  }
  json(type: number, v: unknown) {
    this.receive(type, new TextEncoder().encode(JSON.stringify(v)))
  }
  types() {
    return this.sent.map((m) => m[0])
  }
}

;(globalThis as { WebSocket?: unknown }).WebSocket ??= FakeSocket

function connect() {
  const sock = new FakeSocket()
  const p = new CollabProvider('ws://x', { id: 'u1', name: 'Ann', color: '#000' }, () => sock as unknown as WebSocket)
  sock.open()
  return { p, sock }
}

describe('CollabProvider', () => {
  it('says hello, seeds an empty room and relays edits', () => {
    const { p, sock } = connect()
    expect(sock.types()).toEqual([Msg.hello, Msg.awareness])
    let seeded = 0
    p.on('seed', () => seeded++)
    sock.json(Msg.init, { seed: true, peers: [] })
    sock.receive(Msg.synced)
    expect(p.status).toBe('synced')
    expect(seeded).toBe(1)
    expect(p.takeSeed()).toBe(true)
    expect(p.takeSeed()).toBe(false)

    sock.sent = []
    p.doc.getText('title').insert(0, 'Hi')
    expect(sock.types()).toEqual([Msg.update])

    // Remote updates are applied but not echoed.
    const other = new Y.Doc()
    other.getText('title').insert(0, 'X')
    sock.sent = []
    sock.receive(Msg.update, Y.encodeStateAsUpdate(other))
    expect(p.doc.getText('title').length).toBe(3)
    expect(sock.types()).toEqual([])
    p.destroy()
  })

  it('answers compaction with a snapshot and reports saves', () => {
    const { p, sock } = connect()
    sock.json(Msg.init, { seed: false, peers: [] })
    sock.receive(Msg.synced)
    expect(p.takeSeed()).toBe(false)
    p.doc.getText('title').insert(0, 'abc')
    sock.sent = []
    sock.receive(Msg.compact, new Uint8Array([0, 0, 0, 7]))
    const snap = sock.sent[0]
    expect(snap[0]).toBe(Msg.snapshot)
    expect([...snap.subarray(1, 5)]).toEqual([0, 0, 0, 7])
    const copy = new Y.Doc()
    Y.applyUpdate(copy, snap.subarray(5))
    expect(copy.getText('title').toString()).toBe('abc')

    let saved: [number, string] | null = null
    p.on('saved', (v, by) => (saved = [v, by]))
    sock.json(Msg.saved, { version: 4, by: 'Bob' })
    expect(saved).toEqual([4, 'Bob'])
    p.destroy()
  })

  it('fails when the first connection closes before syncing', () => {
    const { p, sock } = connect()
    sock.onclose?.()
    expect(p.status).toBe('failed')
    p.destroy()
  })
})

describe('setText', () => {
  it('changes only the middle', () => {
    const t = new Y.Doc().getText('t')
    t.insert(0, 'hello world')
    setText(t, 'hello brave world')
    expect(t.toString()).toBe('hello brave world')
    setText(t, 'hello')
    expect(t.toString()).toBe('hello')
    setText(t, '')
    expect(t.toString()).toBe('')
  })
})
