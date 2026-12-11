# KV Store

A small disk-backed key-value store I'm building to learn how LSM-based storage
engines work, mostly following the Bitcask paper. It has a sorted in-memory
index, an append-only WAL, typed rows, range scans, and a small SQL
parser/executor.

## Demo

The REPL running a full CRUD session:

![REPL demo](repl-demo.gif)

## Layout

- `cmd/kvstore` — entry point; runs a quick set/get/del so there's something to run
- `internal/kv` — the low-level key-value store: WAL replay, MemTable, SSTable reads, compaction, `Get`, `Set`, `Del`, `Seek`, and range iterators
- `internal/sstables` — sorted SSTable files and the merged MemTable/SSTable iterator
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

## Persistence and compaction

Writes are appended to the WAL and applied to the in-memory sorted array
(MemTable). Reopening the store replays the WAL, including updates and
tombstones, so the MemTable is rebuilt from `store.wal`.

`Compact()` merges the MemTable with the main SSTable (`store.sst`), writes the
live records to a temporary SSTable beside the destination, atomically renames
it into place, and truncates the WAL. Deleted keys are not written to the
compacted SSTable.

Reads merge the MemTable and SSTable iterators. When both contain a key, the
MemTable entry takes priority. Tombstones remain visible to the merge layer so
deleted keys do not reappear from older SSTable data, and are hidden from normal
iteration.

Current limitations:

- There is one MemTable and one main SSTable; there are no LSM levels yet.
- The WAL and SSTable filenames are fixed (`store.wal` and `store.sst`).
- SSTables do not carry checksums.
- The store does not support concurrent access.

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


## Benchmarks

Measured on Apple M2 / macOS / Go 1.27.4; details in `internal/kv/BENCHMARKS.md`
and `benchmark-results/ops-bench.txt`:

- **Read:** 171.7-796.1 ns (MemTable, 1K-1M records) vs 18440-30746 ns (SSTable, 1K-100K)
- **Write:** 2.45-2.69 ms per durable insert/update/upsert (WAL fsync dominates)
- **Scan:** ~550 MB/s (MemTable) vs ~25 MB/s (SSTable)

```bash
go test -bench=. -benchmem ./...
go test -bench=BenchmarkRead -benchmem ./...  # or BenchmarkWrite / BenchmarkScan
```


## Bottlenecks

Known hot spots, measured in `internal/kv/BENCHMARKS.md`:

| Area | Bottleneck | Impact | Fix |
| --- | --- | --- | --- |
| WAL writes | `fp.Sync()` on every entry | ~2.5 ms per write (~400 writes/s), regardless of dataset size | Group commit: batch entries and fsync once per batch |
| SSTable point reads | `SortedFile.Seek` calls `index()` for every binary-search probe; each `index()` does several `ReadAt`s and allocates fresh key and value slices | 18-31 us per read (vs 0.17-0.8 us MemTable), 24-41 allocs/op | Keep a sparse index in memory; add a block cache; reuse buffers |
| SSTable scans | Two allocations per record through the file iterator | ~25 MB/s (vs ~550 MB/s MemTable), 200K allocs for a 100K-record scan | Reuse decode buffers at the iterator level |
| MemTable reads | Each `Get` builds a levels slice, merged iterator, sorted-array iterator, and deleted-filter wrapper | 4 allocs (160 B) per lookup | Collapse the iterator chain on the point-lookup path |
| MemTable writes | Sorted array insert/delete is O(N) | Slows as the MemTable grows | Buffer writes and merge on flush |
| Concurrency | Single-threaded store | No parallel readers/writers | Add locking or copy-on-write snapshots |


## Roadmap

- [x] **Log-based KV** — serialization, append-only WAL, and fsync
- [x] **Tables** — datatypes, schemas, update modes, and CRUD
- [x] **Simple SQL** — tokenizer, parser, ASTs, and statement execution
- [x] **Range queries** — sortable keys, iterators, inclusive/exclusive bounds, and range scans
- [x] **Advanced SQL** — expressions, precedence, filtering, and SQL ranges
- [x] **LSM-tree storage** — SSTables, atomic compaction, merged iteration, and WAL recovery
- [x] **LSM-tree levels** — multiple SSTables and leveled compaction
- [ ] **Indexing** — secondary indexes and faster lookups
- [ ] **Concurrency** — safe concurrent reads and writes


## Design notes
  
In-memory maps are inconvenient for keeping keys in sorted order, which makes
range queries harder, so the store uses sorted arrays instead.

An array alone is not practical for the full storage engine because inserts and
deletes are O(N), but it is a good fit for the MemTable. The two practical
long-term choices are a B+Tree or an LSM-Tree. Both can evolve from simple
arrays, so the implementation progresses in small steps.

SSTable format:


[ n keys | offset1 | offset2 | ... | offsetn | KV1 | KV2 | ... | KVn ]
