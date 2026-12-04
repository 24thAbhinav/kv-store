# KV Store

A small disk based key-value store I'm building to learn how LSM based storage engines work, mostly
following the Bitcask paper. It currently has an in-memory map, an append-only
WAL, typed rows, and a small SQL parser/executor.

## Layout

- `cmd/kvstore` — entry point; runs a quick set/get/del so there's something to run
- `internal/kv` — the low-level key-value store: `Open`, `Get`, `Set`, `Del`
- `internal/wal` — append-only log entries and their on-disk encoding
- `internal/cells` — typed cells plus schema-aware row key/value encoding
- `internal/db` — schema catalog and typed row CRUD backed by `internal/kv`
- `internal/parser` — SQL parser producing statement ASTs (`StmtSelect`, `StmtCreateTable`, etc.)
- `internal/exec` — executes parsed statement ASTs against `internal/db` via `ExecStmt`

## SQL pipeline

Queries follow this route:

```text
SQL string -> parser (NewParser / parseStmt) -> AST -> exec.ExecStmt(d, stmt) -> db.DB -> kv.KV
```


## Entry format

Every entry is written as:

```
keysize (4 bytes) | valsize (4 bytes) | key | val
```

Sizes are little-endian `uint32`. `Decode` reads from any `io.Reader`, so the
same code will work once entries are read back from a file.

## Cell format

Cells are used by schema-aware rows and support two types:

```
int64:  type (1 byte) | value (8 bytes)
string: type (1 byte) | length (4 bytes) | data
```

Cell types are encoded as `1` for `int64` and `2` for strings. String lengths
are little-endian `uint32` values. A row encodes its table name and primary-key
cells as the key, while non-primary-key cells are encoded as the value.


## Roadmap

- [x] **Log-based KV** — serialization, append-only WAL, and fsync
- [x] **Tables** — datatypes, schemas, update modes, and CRUD
- [x] **Simple SQL** — tokenizer, parser, ASTs, and statement execution
- [ ] **Range queries** — sorting, iterators, and range scans
- [ ] **Advanced SQL** — expressions, precedence, filtering, and SQL ranges
- [ ] **LSM-tree storage** — SSTables, atomic updates, merging, and levels
- [ ] **Indexing** — secondary indexes and faster lookups
- [ ] **Concurrency** — safe concurrent reads and writes
