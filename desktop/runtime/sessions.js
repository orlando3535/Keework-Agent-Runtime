// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-89332348caf46f82febad3e3

'use strict';

const { fail } = require('./projects');
const { projectIndex } = require('./project-context');
const { createHash } = require('node:crypto');
const validID = (s) =>
  typeof s === 'string' && /^[\w.-]{1,160}$/.test(s) && !['.', '..'].includes(s);

class Sessions {
  constructor(engine, projects, state) {
    this.engine = engine;
    this.projects = projects;
    this.store = new (require('./receipts').Receipts)(state);
    this.known = new Map();
    this.receipts = new Map();
    this.admissions = new Map();
  }

  async check(id) {
    if (!validID(id)) throw fail(400, '会话编号无效');
    const directory = await this.engine.directory(id);
    if (!directory || (this.known.has(id) && this.known.get(id) !== directory) ||
        await this.projects.directory(directory) !== directory)
      throw fail(403, '项目目录已变化');
    this.known.set(id, directory);
  }

  async create(directory) {
    const dir = await this.projects.directory(directory);
    const {id} = await this.engine.create(dir);
    if (!validID(id)) throw fail(502, '引擎未返回有效会话');
    this.known.set(id, dir);
    return { id, directory: dir };
  }

  async prompt(id, request) {
    const body = structuredClone(request || {});
    if (!validID(id)) throw fail(400, '会话编号无效');
    if (typeof body.text !== 'string' || !body.text.trim() || !validID(body.idempotency_key))
      throw fail(400, '任务缺少正文或提交编号');
    const key = id + '/' + body.idempotency_key;
    if (body.text.length > 120000) throw fail(413, '任务正文过长');
    if (body.steer && (!validID(body.promptId) || body.teamPlan || body.project_focus))
      throw fail(400, '补充要求仅支持当前任务的文字');
    const signature = createHash('sha256')
      .update(JSON.stringify([body.text, !!body.steer, body.promptId, body.project_focus, body.teamPlan]))
      .digest('hex');
    const previous = this.receipts.get(key);
    if (previous) {
      if (previous.signature !== signature) throw fail(409, '提交编号已用于不同的内容');
      await this.check(id);
      return previous.result;
    }
    const result = this.enqueue(id, () => this.store.run(key, signature, () => this.admit(id, body)));
    this.receipts.set(key, { signature, result });
    try {
      return await result;
    } finally {
      this.receipts.delete(key);
    }
  }
  // Keep stop between the admission it targets and any subsequent submission.
  // A client-side timeout does not mean the engine has finished admitting a turn.
  async enqueue(id, operation) {
    const previous = this.admissions.get(id) || Promise.resolve();
    const result = previous.then(async () => {
      await this.check(id);
      return operation();
    });
    const settled = result.catch(() => {});
    this.admissions.set(id, settled);
    try {
      return await result;
    } finally {
      if (this.admissions.get(id) === settled) this.admissions.delete(id);
    }
  }
  interrupt(id) {
    return this.enqueue(id, async () => {
      return this.engine.interrupt(id);
    });
  }
  async admit(id, body) {
    const input = { text: body.text };
    if (body.steer) return this.engine.steer(id, body.promptId, body.text);
    if (body.teamPlan !== undefined) input.teamPlan = body.teamPlan;
    // Only a newly reserved prompt can reach this point. Replays and steering
    // never trigger a scan. The workspace comes from check(), not the request.
    const directory = this.known.get(id);
    const index = await projectIndex(directory, body.project_focus).catch(() => null);
    if (index) {
      if (await this.projects.directory(directory) !== directory || this.known.get(id) !== directory)
        throw fail(403, '项目目录已变化，请重新选择工作区');
      input.text += index.note;
    }
    const data = await this.engine.prompt(id,input);
    if (!validID(data?.id)) throw fail(502, '引擎未确认收到任务');
    return { id: data.id, ...(index ? { projectIndex: { files:index.files, truncated:index.truncated } } : {}) };
  }
}
module.exports = { Sessions, validID };
