# KV Store

A small disk-backed key-value store I'm building to learn how LSM-based storage
engines work, mostly following the Bitcask paper. It has a sorted in-memory
index, an append-only WAL, typed rows, range scans, and a small SQL
parser/executor.

## Layout

- `cmd/kvstore` — entry point; runs a quick set/get/del so there's something to run
- `internal/kv` — the low-level key-value store: `Open`, `Get`, `Set`, `Del`, `Seek`, and range iterators
- `internal/wal` — append-only log entries and their on-disk encoding
- `internal/cells` — typed cells plus schema-aware row key/value encoding
- `internal/db` — schema catalog, typed row CRUD, and row range iterators backed by `internal/kv`
- `internal/parser` — SQL parser producing statement ASTs (`StmtSelect`, `StmtCreateTable`, etc.)
- `internal/exec` — executes parsed statement ASTs against `internal/db` via `ExecStmt`

## SQL pipeline

Queries follow this route:

```text
SQL string -> parser (NewParser / parseStmt) -> AST -> exec.ExecStmt(d, stmt) -> db.DB -> kv.KV
```


## WAL entry format

Every entry is written as:

```
checksum (4 bytes) | keysize (4 bytes) | valsize (4 bytes) |
deleted (1 byte) | key | val
```

The checksum is CRC32 over the entry payload. Sizes are little-endian `uint32`
values. Deleted entries are tombstones. `Decode` reads from any `io.Reader`.

## Cell format

Cells are used by schema-aware rows and support two types:

```
int64:  type (1 byte) | value (8 bytes)
string: type (1 byte) | length (4 bytes) | data
```

Cell types are encoded as `1` for `int64` and `2` for strings. String lengths
are little-endian `uint32` values in row values.

Primary-key cells use sortable key encoding so byte comparison matches logical
ordering. Integer keys use big-endian encoding with the sign bit flipped, and
string keys escape `0x00` and `0x01` before appending a terminator. A row key
has this shape:

```
table name | 0x00 | type | encoded primary key | ... | 0x00
```

Non-primary-key cells are encoded as the row value.

## Range queries

The database layer supports ascending and descending primary-key scans with
inclusive or exclusive bounds. The low-level KV range iterator compares the
sortable encoded keys, while the DB iterator decodes each key/value pair into a
`cells.Row`.

Example bounds:

```go
req := &db.RangeReq{
    StartCmp: db.OP_GE,
    StopCmp:  db.OP_LE,
    Start:    []cells.Cell{{Type: cells.TypeI64, I64: 10}},
    Stop:     []cells.Cell{{Type: cells.TypeI64, I64: 20}},
}

iter, err := database.Range(schema, req)
```

Use `iter.Valid()`, `iter.Row()`, and `iter.Next()` to consume the results.

## Current limitation

Writes are appended to the WAL and kept in the in-memory sorted index. WAL
replay on process restart is not implemented yet, so reopening the store does
not rebuild the index from existing log entries.

## Run

```bash
go run ./cmd/kvstore
```

## Test

```bash
go test ./...
go test -race ./...
go vet ./...
```


## Roadmap

- [x] **Log-based KV** — serialization, append-only WAL, and fsync
- [x] **Tables** — datatypes, schemas, update modes, and CRUD
- [x] **Simple SQL** — tokenizer, parser, ASTs, and statement execution
- [x] **Range queries** — sortable keys, iterators, inclusive/exclusive bounds, and range scans
- [ ] **Advanced SQL** — expressions, precedence, filtering, and SQL ranges
- [ ] **LSM-tree storage** — SSTables, atomic updates, merging, and levels
- [ ] **Indexing** — secondary indexes and faster lookups
- [ ] **Concurrency** — safe concurrent reads and writes
