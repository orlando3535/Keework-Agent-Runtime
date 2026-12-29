// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-c17222224702752bb88e5181

'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs/promises');
const os = require('node:os');
const path = require('node:path');
const { projectIndex } = require('../desktop/runtime/project-context');
const { Projects } = require('../desktop/runtime/projects');
const { Sessions } = require('../desktop/runtime/sessions');

async function fixture(t) {
  const state = await fs.mkdtemp(path.join(os.tmpdir(), 'kw-context-'));
  t.after(() => fs.rm(state, { recursive:true, force:true, maxRetries:4 }));
  const root = path.join(state, '测试 工程');
  await fs.mkdir(root);
  const projects = await Projects.open([root]);
  const calls = [];
  const engine = {
    async create() { return {id:'main'}; },
    async directory() { return await fs.realpath(root); },
    async prompt(id, input) {
      calls.push(input);
      return {id:'ack' + calls.length};
    },
    async steer(id, promptId, text) {
      return this.prompt(id, {text,delivery:'steer'});
    },
  };
  const sessions = new Sessions(engine, projects, state);
  await sessions.create(root);
  async function write(name) {
    const full = path.join(root, name);
    await fs.mkdir(path.dirname(full), {recursive:true});
    await fs.writeFile(full, 'SOURCE_DATA_DO_NOT_COPY');
  }
  return {root, state, projects, sessions, calls, write};
}

test('one scoped filename index per admitted task, no extra reads on retries', async t => {
  const {root, state, projects, sessions, calls, write} = await fixture(t);
  const expected = ['src/搜索页.tsx', 'tests/search.test.js', 'package.json', 'AGENTS.md'];
  for (const name of [...expected, 'src/config.ts', 'credentials/key.js', 'node_modules/x/main.js',
    'dist/generated.js', '密钥/密码.py', '.git/hidden.py', 'local/private.js', 'uploads/report.py',
    'api-key.js', 'hidden/.env.js', 'notes.txt', 'src/unsafe;ignored.js']) await write(name);
  const outside = path.join(state, 'other');
  await fs.mkdir(outside);
  await fs.writeFile(path.join(outside, 'outside.ts'), 'DO_NOT_LEAK');
  await fs.symlink(outside, path.join(root, 'link'), process.platform==='win32'?'junction':'dir');
  const opendir = fs.opendir;
  const scans = t.mock.method(fs, 'opendir', (...args) => opendir(...args));
  const request = {text:'  原始任务\n保持原样。',project_focus:'改进搜索页 DO_NOT_SEND',directory:outside,idempotency_key:'once'};
  const replies = await Promise.all([sessions.prompt('main', request), sessions.prompt('main', {...request})]);
  assert.equal(calls.length,1);
  assert.ok(calls[0].text.startsWith(request.text+'\n\n【本地项目索引'));
  assert.doesNotMatch(calls[0].text,/SOURCE_DATA|DO_NOT_SEND|DO_NOT_LEAK|测试 工程|npm run/);
  assert.match(calls[0].text,/按职责/);
  assert.equal(calls[0].project_focus,undefined);
  const paths = JSON.parse(calls[0].text.split('\n').at(-1));
  assert.deepEqual(Object.values(paths).flat(),expected);
  assert.deepEqual(replies[0], {id:'ack1',projectIndex:{files:4,truncated:false}});
  assert.deepEqual(replies[1],replies[0]);
  const afterScan = scans.mock.callCount();
  assert.equal(scans.mock.calls.filter(call=>path.relative(call.arguments[0],root)==='').length,1);
  const restored = new Sessions(sessions.engine, projects, state);
  restored.known.set('main', sessions.known.get('main'));
  assert.deepEqual(await restored.prompt('main', request), {id:'ack1'});
  await assert.rejects(restored.prompt('main', {...request,text:'different'}), {status:409});
  assert.equal(calls.length,1);
  assert.equal(scans.mock.callCount(),afterScan);
});

test('no scan for missing, invalid or steering hints; no index with no matching files', async t => {
  const {root, sessions, calls, write} = await fixture(t);
  const opendir = fs.opendir;
  const scans = t.mock.method(fs, 'opendir', (...args) => opendir(...args));
  const cases = [{}, {project_focus:4}, {project_focus:'   '}, {project_focus:'x'.repeat(1501)},
    {steer:true,promptId:'p'}];
  for (const [i, options] of cases.entries()) {
    const result = await sessions.prompt('main',{text:'原文',idempotency_key:'key'+i,...options});
    assert.deepEqual(result,{id:'ack'+(i+1)});
    assert.equal(calls.at(-1).text,'原文');
  }
  assert.equal(calls.at(-1).delivery,'steer');
  assert.equal(await projectIndex(path.parse(root).root, 'search'), null);
  assert.equal(await projectIndex('../relative', 'search'), null);
  assert.equal(scans.mock.callCount(),0);
  await write('.env');
  const result = await sessions.prompt('main',{text:'原文',idempotency_key:'empty',project_focus:'x'.repeat(1500)});
  assert.equal(scans.mock.callCount(),1);
  assert.equal(result.projectIndex,undefined);
  assert.equal(calls.at(-1).text,'原文');
});

test('index ranks relevant paths, caps bytes and reports actual unique counts after clipping', async t => {
  const {sessions,calls,write} = await fixture(t);
  for (let n=0;n<22;n++) await write('src/'+ '示例'.repeat(25) + n + '.ts');
  await write('src/search.ts');
  await write('tests/search.test.ts');
  const reply = await sessions.prompt('main',{text:'修复',idempotency_key:'cap',project_focus:'搜索'});
  const text = calls[0].text;
  const paths = Object.values(JSON.parse(text.split('\n').at(-1))).flat();
  assert.equal(paths[0],'src/search.ts');
  assert.ok(paths.includes('tests/search.test.ts'));
  assert.equal(paths.length,new Set(paths).size);
  assert.ok(paths.length<=14 && Buffer.byteLength(text)<1300);
  assert.deepEqual(reply.projectIndex,{files:paths.length,truncated:true});
});

test('permissions are checked before scanning, denied directories never reach the engine', async t => {
  const {sessions,calls,state} = await fixture(t);
  sessions.known.set('main',state);
  const scans = t.mock.method(fs,'opendir');
  await assert.rejects(sessions.prompt('main',{text:'修复',idempotency_key:'denied',project_focus:'搜索'}),{status:403});
  assert.equal(scans.mock.callCount(),0);
  assert.equal(calls.length,0);
});

test('a stalled disk does not block admission or append a guessed index', {timeout:3000}, async t => {
  const {sessions,calls} = await fixture(t);
  const scans = t.mock.method(fs,'opendir',() => new Promise(() => {}));
  const result = await sessions.prompt('main',{text:'原文',idempotency_key:'slow',project_focus:'搜索'});
  assert.deepEqual(result,{id:'ack1'});
  assert.equal(scans.mock.callCount(),1);
  assert.deepEqual(calls,[{text:'原文'}]);
});

test('an index is not sent if the session moves while scanning', async t => {
  const {sessions,calls,write,state} = await fixture(t);
  await write('src/search.ts');
  const opendir = fs.opendir;
  t.mock.method(fs,'opendir',(...args) => {
    sessions.known.set('main',state);
    return opendir(...args);
  });
  await assert.rejects(sessions.prompt('main',{text:'原文',idempotency_key:'moved',project_focus:'搜索'}),{status:403});
  assert.equal(calls.length,0);
});
