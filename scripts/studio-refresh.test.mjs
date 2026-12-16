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
