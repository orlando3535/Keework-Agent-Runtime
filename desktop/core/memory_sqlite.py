# Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-dbf217938838eddf00628bff

"""Private SQLite adapter embedded in keework-core. One JSON request on stdin.
The Go coordinator holds the per-account writer lock. No server, network or third-party packages.
"""
import base64
import json
import os
import sqlite3
import sys

SCHEMA = """
CREATE TABLE IF NOT EXISTS memories (
  id TEXT PRIMARY KEY NOT NULL,
  scope TEXT NOT NULL,
  content TEXT NOT NULL,
  origin TEXT NOT NULL,
  reason TEXT NOT NULL,
  created INTEGER NOT NULL,
  used INTEGER NOT NULL,
  archived INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS memory_scope ON memories(scope, archived);
CREATE TABLE IF NOT EXISTS memory_vectors (
  note_id TEXT PRIMARY KEY REFERENCES memories(id) ON DELETE CASCADE,
  source TEXT NOT NULL, embedding BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS memory_state (
  singleton INTEGER PRIMARY KEY CHECK(singleton=1),
  history TEXT NOT NULL, last_day TEXT NOT NULL
);
PRAGMA user_version=1;
"""
UPSERT = """
INSERT INTO memories(id,scope,content,origin,reason,created,used,archived)
VALUES (:ID,:Scope,:Text,:Origin,:Reason,:Created,:Used,:Archived)
ON CONFLICT(id) DO UPDATE SET scope=excluded.scope, content=excluded.content,
origin=excluded.origin, reason=excluded.reason, created=excluded.created,
used=excluded.used, archived=excluded.archived
"""


def write(db, req, migrate):
    with db:
        db.execute("BEGIN IMMEDIATE")
        notes = req.get("Notes") or []
        if migrate:
            db.executemany("INSERT INTO memories VALUES (:ID,:Scope,:Text,:Origin,:Reason,:Created,:Used,:Archived)", notes)
            count = db.execute("SELECT COUNT(*) FROM memories").fetchone()[0]
            if count != len(notes):
                raise ValueError("migration row count")
        else:
            db.executemany(UPSERT, notes)
        db.executemany("DELETE FROM memories WHERE id=?", ((i,) for i in req.get("Delete") or []))
        db.executemany("DELETE FROM memory_vectors WHERE note_id=?", ((i,) for i in req.get("Forget") or []))
        for key, value in (req.get("Vectors") or {}).items():
            v = base64.b64decode(value, validate=True)
            if not 0 < len(v) <= 16384 or len(v) % 4:
                raise ValueError("invalid vector")
            db.execute("INSERT OR REPLACE INTO memory_vectors VALUES (?,?,?)", (key, req["Source"], v))
        db.execute("INSERT OR REPLACE INTO memory_state VALUES (1,?,?)",
                   (json.dumps(req.get("History") or []), req.get("LastDay", "")))


def read(db, req):
    state = db.execute("SELECT history,last_day FROM memory_state WHERE singleton=1").fetchone()
    if state is None:
        if req["Op"] != "migrate":
            raise ValueError("memory store not initialized")
        write(db, req, True)
        return {"Migrated": True}
    # Stream rows rather than materializing thousands of base64 strings twice.
    for record in db.execute("""
        SELECT m.id,m.scope,m.content,m.origin,m.reason,m.created,m.used,m.archived,v.embedding
        FROM memories m LEFT JOIN memory_vectors v ON m.id=v.note_id AND v.source=?
        ORDER BY m.rowid""", (req["Source"],)):
        note = dict(zip(("ID", "Scope", "Text", "Origin", "Reason", "Created", "Used", "Archived"), record))
        vec = record[-1]
        if vec and not note["Archived"] and len(vec) <= 16384:
            note["Embedding"] = base64.b64encode(vec).decode("ascii")
        print(json.dumps({"Note": note}, ensure_ascii=False))
    return {"History": json.loads(state[0]), "LastDay": state[1]}


def main():
    os.umask(0o077)
    path = sys.argv[1]
    req = json.load(sys.stdin)
    if req["Op"] != "migrate" and not os.path.isfile(path):
        raise ValueError("missing memory store")
    db = sqlite3.connect(path, timeout=3)
    try:
        db.execute("PRAGMA foreign_keys=ON")
        db.execute("PRAGMA secure_delete=ON")
        db.execute("PRAGMA trusted_schema=OFF")
        version = db.execute("PRAGMA user_version").fetchone()[0]
        if version == 0 and req["Op"] == "migrate":
            db.executescript(SCHEMA)
        elif version != 1:
            raise ValueError("unknown schema")
        if req["Op"] == "save":
            write(db, req, False)
            result = {}
        else:
            result = read(db, req)
        print(json.dumps({"OK": True, **result}))
    finally:
        db.close()


if __name__ == "__main__":
    main()
