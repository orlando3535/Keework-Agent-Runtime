// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-0a7921dad1fc20ecb43868ac

'use strict';

// Use a TRUSTED copy of this verifier when checking an untrusted directory.
// Never load or execute code from the directory being inspected.
const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const pinnedSPKI = '959c204d372688fbef4a8cd2dcbaf3fa2b8ce358ced70de75872a99b7824ce29';
const hash = data => crypto.createHash('sha256').update(data).digest('hex');

function verify(input) {
  const root = fs.realpathSync(input);
  const files = new Map();
  function list(dir, prefix = '') {
    for (const item of fs.readdirSync(dir, {withFileTypes: true})) {
      if (!prefix && item.name === '.git') continue;
      const file = path.join(dir, item.name);
      const rel = prefix + item.name;
      if (item.isSymbolicLink() || fs.realpathSync(file) !== file) throw Error('Unexpected link ' + JSON.stringify(rel));
      if (item.isDirectory()) list(file, rel + '/');
      else if (item.isFile()) files.set(rel, file);
      else throw Error('Not a regular file ' + JSON.stringify(rel));
    }
  }
  list(root);
  function read(name) {
    const file = files.get(name);
    if (!file) throw Error('Missing file ' + JSON.stringify(name));
    if (fs.statSync(file).size > 8 * 1024 * 1024) throw Error('Oversized file');
    return fs.readFileSync(file);
  }
  const publicKey = crypto.createPublicKey(read('KEEWORK.pub'));
  const fp = hash(publicKey.export({format:'der', type:'spki'}));
  if (publicKey.asymmetricKeyType !== 'ed25519' || fp !== pinnedSPKI) throw Error('Untrusted signing key');
  const data = read('KEEWORK.json');
  const sig = read('KEEWORK.json.sig');
  const decoded = Buffer.from(sig.toString('utf8'), 'base64');
  if (!sig.equals(Buffer.from(decoded.toString('base64') + '\n')) || !crypto.verify(null, data, publicKey, decoded))
    throw Error('Invalid release signature');
  const manifest = JSON.parse(data.toString('utf8'));
  if (manifest.spkiSha256 !== fp || manifest.product !== 'Keework Framework' || manifest.version !== '1.1.0')
    throw Error('Unexpected release');
  files.delete('KEEWORK.json');
  files.delete('KEEWORK.json.sig');
  const differences = [];
  for (const [rel, expected] of Object.entries(manifest.sha256)) {
    if (!files.has(rel)) differences.push(['missing', rel]);
    else if (hash(read(rel)) !== expected) differences.push(['modified', rel]);
    files.delete(rel);
  }
  for (const rel of files.keys()) differences.push(['added', rel]);
  if (differences.length) throw Error(JSON.stringify(differences));
  return {product:manifest.product,version:manifest.version,files:Object.keys(manifest.sha256).length,
    publicKey:fp,manifest:hash(data)};
}
if (require.main === module) {
  try {
    console.log(JSON.stringify(verify(process.argv[2] || __dirname), null, 2));
  } catch (error) {
    console.error('FAIL', error.message);
    process.exitCode = 1;
  }
}
module.exports = verify;
