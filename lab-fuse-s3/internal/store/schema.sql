CREATE TABLE IF NOT EXISTS nodes (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 parent_id INTEGER REFERENCES nodes(id) ON DELETE RESTRICT,
 name TEXT NOT NULL,
 kind TEXT NOT NULL CHECK(kind IN ('file','dir')),
 mode INTEGER NOT NULL,
 size INTEGER NOT NULL CHECK(size BETWEEN 0 AND 8388608),
 data BLOB NOT NULL CHECK(length(data)=size AND (kind='file' OR size=0)),
 ctime INTEGER NOT NULL,
 mtime INTEGER NOT NULL,
 UNIQUE(parent_id,name),
 CHECK((id=1 AND parent_id IS NULL AND name='' AND kind='dir') OR
       (id<>1 AND parent_id IS NOT NULL AND name<>'' AND instr(name,'/')=0))
);
INSERT OR IGNORE INTO nodes VALUES(1,NULL,'','dir',493,0,X'',unixepoch(),unixepoch());
