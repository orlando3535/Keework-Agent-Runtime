// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-99de202bfecb668d541781b2

'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs/promises');
const os = require('node:os');
const path = require('node:path');
const { Projects } = require('../desktop/runtime/projects');

async function workspace(t) {
  const root = await fs.mkdtemp(path.join(os.tmpdir(), 'kw-recent-'));
  t.after(() => fs.rm(root, { recursive: true, force: true, maxRetries: 3 }));
  const dir = path.join(root, 'project');
  await fs.mkdir(dir);
  return { dir, root, projects: await Projects.open([dir]) };
}

test('recent files omit uploaded inputs, hidden data, dependencies and junctions', async t => {
  const { projects, dir, root } = await workspace(t);
  const sub = path.join(dir, 'outputs');
  await fs.mkdir(sub);
  const input = await projects.upload(dir, 'source.pdf', Buffer.from('input'));
  await projects.upload(sub, 'example.md', Buffer.from('nested input'));
  await fs.writeFile(path.join(root, 'outside.md'), 'private');
  await fs.symlink(root, path.join(dir, 'shortcut'), 'junction');
  for (const folder of ['.git', 'node_modules']) {
    await fs.mkdir(path.join(dir, folder));
    await fs.writeFile(path.join(dir, folder, 'ignore.md'), 'ignore');
  }
  const result = path.join(sub, 'report.md');
  const at = 1_740_000_000;
  await fs.writeFile(result, 'OK');
  await fs.utimes(result, at, at);
  const expected = [{ path: 'outputs/report.md', size: 2, mtime: at * 1000 }];
  assert.deepEqual(await projects.recent(dir, at, 40), expected);
  assert.deepEqual(await projects.recent(dir, at * 1000, 40), expected);
  assert.deepEqual(await projects.recent(dir, at * 1000 + 1, 40), []);
  assert.equal((await projects.read(dir, input.path)).size, 5);
  await assert.rejects(projects.recent(root), { status: 403 });
});

test('recent results stay bounded, sorted across batches and fresh after editing', async t => {
  const { projects, dir } = await workspace(t);
  const at = 1_740_000_000;
  const count = 480;
  for (let start = 0; start < count; start += 32) {
    await Promise.all(Array.from({ length: 32 }, async (_, offset) => {
      const i = start + offset;
      const file = path.join(dir, String(i).padStart(3, '0') + '.txt');
      await fs.writeFile(file, 'a');
      const mtime = at + Math.floor(i / 2);
      await fs.utimes(file, mtime, mtime);
    }));
  }
  const list = await projects.recent(dir, 0, 1000);
  assert.equal(list.length, 200);
  assert.deepEqual(list.slice(0, 3).map(r => r.path), ['478.txt', '479.txt', '476.txt']);
  const edited = path.join(dir, '001.txt');
  await fs.utimes(edited, at + count, at + count);
  assert.deepEqual((await projects.recent(dir, 0, 2)).map(r => r.path), ['001.txt', '478.txt']);
});
