import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { setImmediate } from 'node:timers/promises';
import { test } from 'node:test';
import vm from 'node:vm';

const script = readFileSync(new URL('../internal/web/static/studio.js', import.meta.url), 'utf8');

function studio() {
  const inputs = new Map();
  const nodes = new Map();
  const responses = new Map();
  const rendered = [];
  const messages = [];
  const policyReset = [];
  let clears = 0;
  function node(id) {
    if (!nodes.has(id)) nodes.set(id, {
      elements: { namedItem: name => inputs.get(name) },
      addEventListener(name, handler) { this[name] = handler; },
    });
    return nodes.get(id);
  }
  const context = vm.createContext({
    document: { getElementById: node, querySelectorAll: () => [] },
    location: { hash: '#research' },
    window: { addEventListener() {} },
    fetch: path => new Promise((resolve, reject) => {
      const topic = new URL(path, 'http://localhost').searchParams.get('topic');
      responses.set(topic, { resolve, reject });
    }),
    noteRender: (value, reset) => { rendered.push(value); policyReset.push(reset); },
    noteClear: () => { clears++; },
    noteMessage: message => messages.push(message),
  });
  vm.runInContext(script, context);
  vm.runInContext(`
    render = (value, reset) => noteRender(value.topic, reset);
    clearDraft = noteClear;
    announce = noteMessage;
  `, context);
  return {
    rendered, messages, policyReset,
    resetPolicy() { return vm.runInContext("refresh(true)", context); },
    clears: () => clears,
    choose(topic) {
      inputs.set('topic', { value: topic });
      node('research-filter').submit({ preventDefault() {} });
    },
    async complete(topic) {
      responses.get(topic).resolve({ ok: true, json: async () => ({ topic }) });
      await setImmediate();
    },
    async fail(topic) {
      responses.get(topic).reject(new Error('Request failed: ' + topic));
      await setImmediate();
    },
  };
}

test('a slower older Source review response cannot replace the selected topic', async () => {
  const app = studio();
  app.choose('slow');
  app.choose('current');
  await app.complete('current');
  await app.complete('slow');
  await app.complete('');
  assert.deepEqual(app.rendered, ['current']);
  assert.equal(app.clears(), 1);
});

test('a stale failure does not mask the current Source review result', async () => {
  const app = studio();
  await app.complete('');
  app.choose('old');
  app.choose('current');
  await app.complete('current');
  await app.fail('old');
  assert.deepEqual(app.rendered, ['', 'current']);
  assert.deepEqual(app.messages, []);
  app.choose('failed');
  await app.fail('failed');
  assert.match(app.messages[0], /Request failed: failed/);
});

test('a superseding filter still applies a requested policy refresh', async () => {
  const app = studio();
  await app.complete('');
  const reset = app.resetPolicy();
  app.choose('current');
  await app.complete('current');
  await app.complete('');
  await reset;
  assert.deepEqual(app.rendered, ['', 'current']);
  assert.deepEqual(app.policyReset, [true, true]);
  app.choose('next');
  await app.complete('next');
  assert.equal(app.policyReset.at(-1), false);
});

function ledger() {
  const nodes = new Map();
  const pending = [];
  const counts = [];
  const messages = [];
  function node(id) {
    if (!nodes.has(id)) nodes.set(id, {
      addEventListener(name, handler) { this[name] = handler; },
    });
    return nodes.get(id);
  }
  const context = vm.createContext({
    document: { getElementById: node, querySelectorAll: () => [] },
    location: { hash: '#desk' },
    window: { addEventListener() {} },
    fetch: path => {
      if (path === '/api/studio?topic=') return new Promise(() => {});
      const respond = body => ({ ok: true, json: async () => body });
      if (!path.startsWith('/api/timeline?')) return Promise.resolve(respond([]));
      return new Promise((resolve, reject) => pending.push({
        cursor: +new URL(path, 'http://localhost').searchParams.get('after'),
        resolve(page) { resolve(respond(page)); },
        reject,
      }));
    },
    noteFill: (id, count) => { if (id === 'events') counts.push(count); },
    noteError: message => messages.push(message),
  });
  vm.runInContext(script, context);
  vm.runInContext(`
    element = () => ({ append() {} });
    fill = (id, items) => noteFill(id, items.length);
    announce = message => noteError(message);
  `, context);
  return {
    pending, counts, messages,
    reset: () => vm.runInContext('refreshLedger(true)', context),
    click: () => node('load-events').click(),
    disabled: () => node('load-events').disabled,
  };
}

const timelinePage = (start, count) => Array.from({ length: count }, (_, i) => ({
  sequence: start + i, kind: 'queued', at: '2026-01-01T00:00:00Z', data: {},
}));

test('ledger load-more sends one request for each cursor while the page is loading', async () => {
  const app = ledger();
  const first = app.reset();
  app.pending[0].resolve(timelinePage(1, 500));
  await first;
  app.click();
  app.click();
  assert.equal(app.disabled(), true);
  assert.deepEqual(app.pending.map(request => request.cursor), [0, 500]);
  app.pending[1].resolve(timelinePage(501, 1));
  await setImmediate();
  assert.deepEqual(app.counts, [500, 501]);
  assert.equal(app.disabled(), true);
});

test('a reset supersedes a pending ledger page without appending its results', async () => {
  const app = ledger();
  const first = app.reset();
  app.pending[0].resolve(timelinePage(1, 500));
  await first;
  app.click();
  const reset = app.reset();
  app.pending[2].resolve(timelinePage(1, 1));
  await reset;
  app.pending[1].resolve(timelinePage(501, 1));
  await setImmediate();
  assert.deepEqual(app.counts, [500, 1]);
  assert.deepEqual(app.messages, []);
});
