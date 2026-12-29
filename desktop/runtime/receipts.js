// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-7b1c971b81afb2328dc13fb1

'use strict';

const fs = require('node:fs/promises');
const path = require('node:path');
const { createHash, randomUUID } = require('node:crypto');
const { fail } = require('./projects');

// A crashed or timed-out admission may already have reached the model.
// Keep its on-disk reservation so a reconnect cannot silently send it twice.
class Receipts {
  constructor(state) {
    this.folder = path.join(state, 'admissions');
  }
  async run(key, signature, submit) {
    await fs.mkdir(this.folder, { recursive: true, mode: 0o700 });
    const name = createHash('sha256').update(key).digest('hex');
    const file = path.join(this.folder, name + '.json');
    const reservation = JSON.stringify({ signature });
    try {
      await fs.writeFile(file, reservation, { flag: 'wx', mode: 0o600 });
    } catch (e) {
      if (e.code !== 'EEXIST') throw e;
      const previous = await fs
        .readFile(file, 'utf8')
        .then(JSON.parse)
        .catch(() => null);
      if (!previous || previous.signature !== signature) throw fail(409, '提交编号冲突');
      if (!previous.id) throw fail(409, '之前的提交回执尚未确认，请先查看会话记录');
      return { id: previous.id };
    }
    const result = await submit();
    const tmp = file + '.' + randomUUID();
    try {
      await fs.writeFile(tmp, JSON.stringify({ signature, id: result.id }), {
        mode: 0o600,
        flag: 'wx',
      });
      await fs.rename(tmp, file);
    } finally {
      await fs.rm(tmp, { force: true }).catch(() => {});
    }
    return result;
  }
}
module.exports = { Receipts };
