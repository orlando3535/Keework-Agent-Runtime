// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-f300dd344f20130e41e258f8

'use strict';

const fs = require('node:fs/promises');
const path = require('node:path');
const { randomUUID } = require('node:crypto');

const MAX_SCAN_ENTRIES = 40_000;
const STAT_BATCH_SIZE = 32;

function newestFirst(a, b) {
  return b.mtime - a.mtime || (a.path < b.path ? -1 : a.path > b.path ? 1 : 0);
}

function inside(root, target) {
  const rel = path.relative(root, target);
  return !rel || (!path.isAbsolute(rel) && rel !== '..' && !rel.startsWith('..' + path.sep));
}

function fail(status, message) {
  return Object.assign(new Error(message), { status });
}

class Projects {
  static async open(roots) {
    const result = new Projects();
    result.roots = [];
    for (const root of roots) {
      const resolved = await fs.realpath(root).catch(() => null);
      if (resolved && !result.roots.includes(resolved)) result.roots.push(resolved);
    }
    if (!result.roots.length) throw new Error('工作区不存在');
    return result;
  }
  async directory(value) {
    if (value && !path.isAbsolute(value)) throw fail(400, '请选择绝对工作目录');
    const dir = await fs.realpath(value || this.roots[0]);
    if (!this.roots.some((root) => inside(root, dir)) || !(await fs.stat(dir)).isDirectory())
      throw fail(403, '不在授权工作目录内');
    return dir;
  }
  async file(dir, name) {
    dir = await this.directory(dir);
    if (typeof name !== 'string' || !name || name.includes('\0')) throw fail(400, '文件名无效');
    const resolved = path.resolve(dir, name);
    if (!inside(dir, resolved)) throw fail(403, '不在当前项目内');
    const target = await fs.realpath(resolved);
    if (!inside(dir, target) || path.relative(resolved, target)) throw fail(403, '文件路径已变化');
    const stat = await fs.lstat(target);
    if (!stat.isFile() || stat.nlink !== 1)
      throw fail(403, '不在当前项目内');
    return target;
  }
  async read(directory, name, maximum) {
    const dir = await this.directory(directory),
      file = await this.file(dir, name);
    const stat = await fs.stat(file);
    const limit = Math.min(Math.max(Number(maximum) || 8 * 1024 * 1024, 1), 32 * 1024 * 1024);
    if (stat.size > limit) throw fail(413, '文件超过预览大小限制');
    const bytes = await fs.readFile(file);
    const binary =
      bytes.includes(0) ||
      /\.(png|jpe?g|gif|webp|svg|bmp|avif|pdf|zip|office|docx?|pptx?|xlsx?|mp[34]|wav)$/i.test(
        file
      );
    return {
      path: path.relative(dir, file),
      size: bytes.length,
      encoding: binary ? 'base64' : 'utf8',
      content: bytes.toString(binary ? 'base64' : 'utf8'),
    };
  }
  async upload(directory, name, data) {
    if (
      !name ||
      path.win32.basename(name) !== name ||
      path.posix.basename(name) !== name ||
      /[<>:"|?*\x00-\x1f]/.test(name) ||
      /[. ]$/.test(name)
    )
      throw fail(400, '文件名无效');
    const dir = await this.directory(directory),
      uploads = path.join(dir, 'uploads');
    await fs.mkdir(uploads, { recursive: true });
    if (!inside(dir, await fs.realpath(uploads))) throw fail(403, '附件目录无效');
    const file = path.join(uploads, randomUUID() + '-' + name);
    await fs.writeFile(file, data, { flag: 'wx', mode: 0o600 });
    return {
      path: path.relative(dir, file).split(path.sep).join('/'),
      name,
      size: data.length,
      directory: dir,
    };
  }
  async recent(directory, since = 0, limit = 50) {
    const dir = await this.directory(directory);
    // Existing callers send Unix seconds, newer clients can pass Date.now().
    const cutoff = since < 1e11 ? since * 1000 : Number(since);
    const maxResults = Math.min(200, Math.max(0, Math.floor(limit) || 0));
    if (!maxResults) return [];
    const folders = [dir];
    const batch = [];
    const list = [];
    let remaining = MAX_SCAN_ENTRIES;

    async function readBatch() {
      const stats = await Promise.all(batch.map(file => fs.lstat(file).catch(() => null)));
      for (const [index, stat] of stats.entries()) {
        if (!stat?.isFile() || stat.mtimeMs < cutoff) continue;
        list.push({
          path: path.relative(dir, batch[index]).split(path.sep).join('/'),
          size: stat.size,
          mtime: stat.mtimeMs,
        });
      }
      batch.length = 0;
      // Keep only the newest candidates, even for an unfiltered request.
      if (list.length > maxResults + 256) list.sort(newestFirst).length = maxResults;
    }

    for (let i = 0; i < folders.length && remaining; i++) {
      const current = folders[i];
      // A directory queued earlier may have been replaced by a junction.
      const resolved = await fs.realpath(current).catch(() => null);
      if (!resolved || path.relative(current, resolved)) continue;
      const entries = await fs.opendir(current, { bufferSize: 128 }).catch(() => null);
      if (!entries) continue;
      for await (const item of entries) {
        if (!remaining) break;
        remaining--;
        if (item.isSymbolicLink() || item.name.startsWith('.')) continue;
        if (item.isDirectory()) {
          if (!/^(uploads|node_modules)$/i.test(item.name)) folders.push(path.join(current, item.name));
        } else if (item.isFile()) {
          batch.push(path.join(current, item.name));
          if (batch.length === STAT_BATCH_SIZE) await readBatch();
        }
      }
    }
    if (batch.length) await readBatch();
    return list.sort(newestFirst).slice(0, maxResults);
  }
}
module.exports = { Projects, inside, fail };
