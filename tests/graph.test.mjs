import assert from 'node:assert/strict'
import { registerHooks } from 'node:module'
import { beforeEach, test } from 'node:test'

const nodes = new Map()
const edges = new Map()
const graph = {
  hasNode: (id) => nodes.has(id),
  getNodeData(id) {
    if (!nodes.has(id)) throw new Error(`Unknown node ${id}`)
    return nodes.get(id)
  },
  addNodeData(items) {
    for (const item of items) nodes.set(item.id, item)
  },
  updateNodeData(items) {
    for (const item of items) {
      if (nodes.has(item.id)) nodes.set(item.id, item)
    }
  },
  removeNodeData(ids) {
    for (const id of ids) nodes.delete(id)
  },
  addEdgeData(items) {
    for (const item of items) edges.set(item.id, item)
  },
  removeEdgeData(selectIds) {
    for (const id of selectIds([...edges.values()])) edges.delete(id)
  },
}

const storage = new Map()
Object.defineProperty(globalThis, 'localStorage', {
  configurable: true,
  value: {
    getItem: (key) => storage.get(key) ?? null,
    setItem: (key, value) => storage.set(key, value),
  },
})
globalThis.window = new EventTarget()

// Load the production graph and resource cache without booting the browser renderer.
const graphModule = new URL('../frontend/js/graph.js', import.meta.url).href
globalThis.kubeviewTestGraph = graph
const hooks = registerHooks({
  resolve(specifier, context, nextResolve) {
    if (context.parentURL === graphModule && specifier === './main.js') {
      return { url: 'data:text/javascript,export const graph = globalThis.kubeviewTestGraph', shortCircuit: true }
    }
    return nextResolve(specifier, context)
  },
})
const { addResource, updateResource } = await import(graphModule)
hooks.deregister()
delete globalThis.kubeviewTestGraph
const { clearCache } = await import('../frontend/js/cache.js')
const { getConfig, saveConfig } = await import('../frontend/js/config.js')
const defaults = getConfig()

const resource = (kind, uid, owner) => ({
  kind,
  spec: {},
  status: {},
  metadata: { uid, name: uid, ownerReferences: owner ? [{ uid: owner }] : [] },
})
const deployment = resource('Deployment', 'deployment')
const replicaSet = (replicas) => ({
  ...resource('ReplicaSet', 'replica-set', 'deployment'),
  spec: { replicas },
  status: { replicas },
})
const pod = resource('Pod', 'pod', 'replica-set')

beforeEach(async () => {
  nodes.clear()
  edges.clear()
  clearCache()
  await saveConfig({ ...defaults, hideEmptyReplicaSets: true })
  addResource(deployment)
})

for (const podBeforeScaleUp of [true, false]) {
  test(`restores the ReplicaSet and its edges when the Pod arrives ${podBeforeScaleUp ? 'before' : 'after'} scale-up`, async () => {
    addResource(replicaSet(0))
    assert.equal(graph.hasNode('replica-set'), false)

    if (podBeforeScaleUp) addResource(pod)
    await updateResource(replicaSet(1))
    if (!podBeforeScaleUp) addResource(pod)

    assert.equal(graph.hasNode('replica-set'), true)
    assert.deepEqual([...edges.keys()].sort(), ['deployment.replica-set', 'replica-set.pod'])

    await updateResource(replicaSet(0))
    assert.equal(graph.hasNode('replica-set'), false)
    assert.equal(graph.hasNode('pod'), true)
    assert.equal(edges.size, 0)

    await updateResource(replicaSet(1))
    assert.equal(graph.hasNode('replica-set'), true)
    assert.deepEqual([...edges.keys()].sort(), ['deployment.replica-set', 'replica-set.pod'])
  })
}

test('preserves zero-replica nodes with the empty-ReplicaSet filter disabled', async () => {
  await saveConfig({ ...defaults, hideEmptyReplicaSets: false })
  addResource(replicaSet(0))
  addResource(pod)
  await updateResource(replicaSet(1))
  await updateResource(replicaSet(0))

  assert.equal(graph.hasNode('replica-set'), true)
  assert.deepEqual([...edges.keys()].sort(), ['deployment.replica-set', 'replica-set.pod'])
})

test('keeps a scaled-up ReplicaSet out of the graph when its kind is filtered', async () => {
  await saveConfig({ ...defaults, hideEmptyReplicaSets: true, resFilter: ['Deployment', 'Pod'] })
  addResource(replicaSet(0))
  addResource(pod)
  await updateResource(replicaSet(1))

  assert.equal(graph.hasNode('replica-set'), false)
  assert.equal(graph.hasNode('pod'), true)
  assert.equal(edges.size, 0)
})
