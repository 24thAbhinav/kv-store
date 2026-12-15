# Current KV Store Benchmark Baseline

This report describes the implementation currently present in the repository. It is intended to define a baseline before SSTable persistence, SSTable lookups, SSTable range scans, compaction, and Bloom filters are implemented.

The current storage path is the code under `internal/kv`, with the optional typed-row layer under `internal/db` and `internal/cells`. The SQL parser and executor sit above that path and are not required to benchmark the storage engine itself.

The repository currently also contains an untracked `internal/sstables/sortedfile.go`. It is only a declaration scaffold and is not part of the working storage path. Its `CreateFromSorted` declaration has no body, so `go test ./...` currently fails while the implemented packages pass.

## 1. Current Architecture

### Package layout

| Package | Role |
| --- | --- |
| `internal/kv` | Low-level key/value engine. Owns sorted in-memory keys and values, point operations, and iterators. |
| `internal/wal` | Append-only log entry encoding, decoding, file opening, writes, fsync, and sequential reads. |
| `internal/cells` | Typed cells, sortable primary-key encoding, and row key/value encoding. |
| `internal/db` | Schema cache, typed row CRUD, and typed row iterators backed by `internal/kv`. |
| `internal/exec` | SQL statement execution over `internal/db`; adds SQL parsing/execution overhead and is not the direct storage API. |
| `internal/sstables` | Incomplete scaffold only; no SSTable persistence or lookup is currently wired into `kv.KV`. |

### In-memory representation

`internal/kv.KV` stores the complete live dataset in two parallel slices:

```go
type KV struct {
	log  wal.Log
	keys [][]byte
	vals [][]byte
}
```

Source: `internal/kv/store.go:12-16`.

The key slice is kept sorted according to `bytes.Compare`. The value at `vals[i]` belongs to `keys[i]`. There is no map, tree, skip list, memtable abstraction, cache, or SSTable in the current implementation.

`Open` always creates new empty slices and opens the WAL:

```go
func (kv *KV) Open() error {
	kv.keys = make([][]byte, 0)
	kv.vals = make([][]byte, 0)
	kv.log = wal.Log{FileName: "store.wal"}
	if err := kv.log.Open(); err != nil {
		return err
	}
	return nil
}
```

Source: `internal/kv/store.go:18-29`.

The engine stores the caller-provided key and value slices directly. `SetEx` does not clone them before putting them in `keys` or `vals` (`internal/kv/store.go:86-100`). Benchmark fixtures therefore need stable, non-mutated byte slices.

### Ordering

New keys are inserted at the lower-bound position returned by `slices.BinarySearchFunc` and `bytes.Compare`:

```go
idx, exists := slices.BinarySearchFunc(
	kv.keys,
	key,
	bytes.Compare,
)
```

Source: `internal/kv/store.go:64-69`.

For a new key, `slices.Insert` shifts the existing tail and inserts both the key and value at the same index (`internal/kv/store.go:95-100`). Thus the live key order is lexicographic byte order. The implementation does not sort at read time.

The typed row layer deliberately encodes primary keys so byte order matches logical order. Integer primary keys use big-endian `uint64(value) ^ (1 << 63)` and string primary keys escape `0x00` and `0x01` before appending a terminator (`internal/cells/cell.go:54-81`). A row key consists of the table prefix, primary-key type bytes, encoded primary-key cells, and a final `0x00` terminator (`internal/cells/row.go:29-37`).

### Top-level call graph

The low-level write path is:

```text
KV.Set
  -> KV.SetEx(..., ModeUpsert)
     -> slices.BinarySearchFunc(keys, key, bytes.Compare)
     -> wal.Log.Write
        -> Entry.Encode
        -> os.File.Write
        -> os.File.Sync
     -> replace vals[idx], or slices.Insert keys/vals
```

The typed row write path is:

```text
DB.Insert / DB.Upsert / DB.Update
  -> validateRow
  -> Row.EncodeKey
  -> Row.EncodeVal
  -> KV.SetEx
```

Sources: `internal/db/db.go:89-114`, `internal/cells/row.go:29-61`, and `internal/kv/store.go:63-103`.

The low-level read path is:

```text
KV.Get
  -> slices.BinarySearchFunc(keys, key, bytes.Compare)
  -> return vals[idx]
```

The typed row read path is:

```text
DB.Select
  -> validateRow
  -> Row.EncodeKey
  -> KV.Get
  -> Row.DecodeVal
```

Sources: `internal/kv/store.go:38-51` and `internal/db/db.go:63-87`.

SQL execution adds another path. `execSelect` obtains a schema, converts the condition to a range, calls `DB.Range`, decodes each row, evaluates selected expressions, and appends the results (`internal/exec/exec.go:282-309`). Therefore SQL `SELECT` is not equivalent to a direct `DB.Select` benchmark.

## 2. Write Path

### Low-level insert or upsert

The public low-level API is:

```go
func (kv *KV) Set(key []byte, val []byte) (updated bool, err error)
```

Source: `internal/kv/store.go:105-109`.

`Set` delegates to:

```go
func (kv *KV) SetEx(key []byte, val []byte, mode UpdateMode) (bool, error)
```

Source: `internal/kv/store.go:53-103`.

`SetEx` first performs a binary search. `ModeInsert` rejects an existing key, `ModeUpdate` rejects a missing key, and `ModeUpsert` accepts either case. Rejected operations return without writing a WAL entry or mutating the slices (`internal/kv/store.go:70-84`).

For an accepted operation, the WAL write happens before the in-memory mutation:

```go
ent := &wal.Entry{
	Key: key,
	Val: val,
}

if err := kv.log.Write(ent); err != nil {
	return false, err
}

if exists {
	kv.vals[idx] = val
} else {
	kv.keys = slices.Insert(kv.keys, idx, key)
	kv.vals = slices.Insert(kv.vals, idx, val)
}
```

Source: `internal/kv/store.go:86-100`.

Consequences for benchmarking:

- A successful write includes binary search, WAL encoding, file write, file `Sync`, and either value replacement or slice insertion.
- A new-key write may shift `O(N)` key and value elements after the insertion point.
- A successful update of an existing key does not shift the slices, but still includes WAL encoding and fsync.
- The boolean return value is `true` only when an existing value was replaced.
- A rejected `ModeInsert` or `ModeUpdate` operation is not a write-throughput measurement because it does no WAL or data mutation.

### Typed row insertion

The row API is:

```go
func (db *DB) Insert(schema *cells.Schema, row cells.Row) (updated bool, err error)
func (db *DB) Upsert(schema *cells.Schema, row cells.Row) (updated bool, err error)
func (db *DB) Update(schema *cells.Schema, row cells.Row) (updated bool, err error)
```

Sources: `internal/db/db.go:89-114`.

Each validates row length, encodes the primary-key portion into a sortable key, encodes all non-primary-key cells into the value, and calls the corresponding `KV.SetEx` mode. This measures row encoding in addition to the KV engine. It is useful as an application-level storage baseline, but it should be kept separate from direct `internal/kv` numbers.

### Delete

The low-level API is:

```go
func (kv *KV) Del(key []byte) (deleted bool, err error)
```

Source: `internal/kv/store.go:111-134`.

`Del` binary-searches the key. A missing key returns `(false, nil)` without a log entry. An existing key writes a tombstone, then deletes both slice elements:

```go
entry := wal.Entry{
	Key:     key,
	Deleted: true,
}

if err := kv.log.Write(&entry); err != nil {
	return false, err
}

kv.keys = slices.Delete(kv.keys, idx, idx+1)
kv.vals = slices.Delete(kv.vals, idx, idx+1)
```

Source: `internal/kv/store.go:121-130`.

Deletion is therefore a mutating, fsync-backed operation and can shift the tail of both slices. `DB.Delete` validates and encodes a row key, then delegates to `KV.Del` (`internal/db/db.go:116-123`).

## 3. Read Path

### Point lookup: existing key

The direct API is:

```go
func (kv *KV) Get(key []byte) (val []byte, ok bool, err error)
```

Source: `internal/kv/store.go:38-51`.

It uses `slices.BinarySearchFunc` over the sorted key slice. On success it returns `kv.vals[idx]` directly. There is no value copy in the function and no disk read. It returns the internal value slice to the caller.

### Point lookup: missing key

A missing key returns:

```go
return nil, false, ErrKeyNotFound
```

Source: `internal/kv/store.go:46-48`.

The benchmark should measure missing keys separately from existing keys because both perform the binary search, but only the existing-key case indexes into `vals` and returns a value.

### Typed point lookup

The typed API is:

```go
func (db *DB) Select(schema *cells.Schema, row cells.Row) (ok bool, err error)
```

Source: `internal/db/db.go:63-87`.

The caller supplies a row containing the primary-key cells. `Select` encodes that row key, calls `KV.Get`, and decodes the stored non-primary-key value into the same row. The DB layer therefore measures key serialization and value decoding in addition to the binary search.

### Schema lookup

`DB.GetSchema` first checks the in-memory `Tables` map. On a cache miss it attempts `KV.Get([]byte("@schema_" + table))`, then JSON-decodes the stored schema and caches it (`internal/db/db.go:34-60`). Schema lookup is not part of a direct `DB.Select` call when a schema pointer is already supplied.

## 4. Range Query and Iterator Implementation

### Low-level iterator initialization

The low-level seek API is:

```go
func (kv *KV) Seek(key []byte) (*KVIterator, error)
```

Source: `internal/kv/iterator.go:14-17`.

It computes a lower-bound position with `slices.BinarySearchFunc` and stores the current slice headers and position in a newly allocated iterator:

```go
pos, _ := slices.BinarySearchFunc(kv.keys, key, bytes.Compare)
return &KVIterator{keys: kv.keys, vals: kv.vals, pos: pos}, nil
```

`Seek` does not copy keys or values. It is a binary search followed by iterator construction.

### `KVIterator` behavior

The iterator structure is:

```go
type KVIterator struct {
	keys [][]byte
	vals [][]byte
	pos  int
}
```

Source: `internal/kv/iterator.go:8-12`.

Its methods are:

```go
func (iter *KVIterator) Valid() bool {
	return 0 <= iter.pos && iter.pos < len(iter.keys)
}

func (iter *KVIterator) Key() []byte { return iter.keys[iter.pos] }
func (iter *KVIterator) Val() []byte { return iter.vals[iter.pos] }

func (iter *KVIterator) Next() error {
	if iter.pos < len(iter.keys) {
		iter.pos++
	}
	return nil
}

func (iter *KVIterator) Prev() error {
	if iter.pos >= 0 {
		iter.pos--
	}
	return nil
}
```

Source: `internal/kv/iterator.go:19-35`.

Iteration is sequential after the initial seek. `Next` and `Prev` only change an integer position; they do not perform repeated binary searches. `Key` and `Val` return existing byte slices without copying. Calling `Key` or `Val` while invalid would index outside the slice, so the caller must check `Valid` first.

There are no explicit allocations in `Valid`, `Next`, `Prev`, `Key`, or `Val`. `Seek` returns a pointer to a new iterator, and compiler escape analysis determines whether that object is heap allocated in a particular benchmark context. `Range` also constructs a range iterator.

### Bounded low-level ranges

The range API is:

```go
func (kv *KV) Range(start, stop []byte, desc bool) (*RangedKVIter, error)
```

Source: `internal/kv/range.go:47-65`.

It calls `Seek(start)`. Ascending scans begin at the first key greater than or equal to `start`; `Valid` remains true while the current key is less than or equal to `stop`. Descending scans begin at `start` when present, or step back one position when `Seek` lands after `start`; `Valid` remains true while the current key is greater than or equal to `stop`.

The range iterator delegates `Key`, `Val`, and movement to the underlying `KVIterator`. Its stop-bound check is performed by `Valid`, not by a separate seek for every row (`internal/kv/range.go:11-43`).

This means a range scan is:

```text
one binary search for the start
  + one position check per row
  + one position increment/decrement per row
```

It is not a sequence of point lookups.

### Typed row iterator

`internal/db.RowIterator` wraps either a `KVIterator` or `RangedKVIter` through this interface:

```go
type KVReader interface {
	Key() []byte
	Val() []byte
	Valid() bool
	Next() error
}
```

Source: `internal/db/iterator.go:11-16`.

`DB.Seek` performs a key encoding, calls `KV.Seek`, allocates one row with `schema.NewRow`, and decodes the initial KV entry (`internal/db/iterator.go:65-85`). `DB.Range` performs the same row iterator setup after constructing encoded range boundaries (`internal/db/range.go:32-54`).

On every `RowIterator.Next`, the wrapped KV iterator advances and `decodeKVIter` decodes the current key and value into the iterator's reused `cells.Row` (`internal/db/iterator.go:33-39` and `42-62`). `Row()` returns that same row value:

```go
func (iter *RowIterator) Row() cells.Row {
	return iter.row
}
```

Source: `internal/db/iterator.go:25-31`.

The row is reused. A consumer that needs to retain each result must copy it; the current iterator does not produce a new row per step.

For a string primary key, `decodeStrKey` builds a decoded byte slice with `append` (`internal/cells/cell.go:118-152`), so typed iteration can allocate while decoding string primary keys. For string values, `DecodeVal` sets `cell.Str` to a subslice of the encoded value (`internal/cells/cell.go:197-211`) rather than copying the string.

### Iterator validity after mutation

Iterators capture the `keys` and `vals` slice headers at initialization. `SetEx` and `Del` can replace those slice headers and can reallocate or shift their backing arrays. There is no version check, lock, snapshot, or invalidation flag. Consequently, mutation during iteration is not a defined stable-snapshot workload:

- An iterator can continue over an old backing array after a growth reallocation.
- In-place insertion/deletion can change elements visible through an existing iterator.
- The iterator's captured length can differ from the current `KV` length.
- There is no concurrency protection anywhere in `KV`, `KVIterator`, `RangedKVIter`, or `DB`.

Benchmarks should preload the store, stop mutating it, and then measure reads or scans. Mutation-during-iteration should not be used as a reliable baseline.

## 5. Serialization and Persistence

### WAL entry encoding

`wal.Entry` is:

```go
type Entry struct {
	Key     []byte
	Val     []byte
	Deleted bool
}
```

Source: `internal/wal/entry.go:10-14`.

The encoded record is:

```text
checksum (4 bytes) | key length (4 bytes) | value length (4 bytes) |
deleted (1 byte) | key bytes | value bytes
```

Lengths are little-endian `uint32` values. The CRC32 checksum covers the payload after the checksum field (`internal/wal/entry.go:18-36`). `Entry.Encode` allocates one complete byte slice for every record.

The decode API is:

```go
func (ent *Entry) Decode(r io.Reader) error
```

Source: `internal/wal/entry.go:39-90`.

`Decode` allocates buffers for the fixed-size header portions, allocates new key and value slices, reads them, allocates another checksum-validation buffer, and computes CRC32. It is therefore a meaningful serialization/deserialization benchmark target separate from file I/O.

### WAL file behavior

The WAL API is:

```go
func (log *Log) Open() error
func (log *Log) Close() error
func (log *Log) Write(ent *Entry) error
func (log *Log) Read(ent *Entry) (eof bool, err error)
```

Sources: `internal/wal/log.go:33-68`.

`Open` uses `os.O_RDWR|os.O_CREATE|os.O_APPEND` and creates the file if absent. It also fsyncs the containing directory after opening (`internal/wal/log.go:10-29`). `Write` encodes, appends, and calls `fp.Sync()` for every entry (`internal/wal/log.go:47-54`). `Read` calls `Entry.Decode` on the file handle and translates EOF or unexpected EOF into `eof=true` (`internal/wal/log.go:56-68`).

The `KV` write path uses `Log.Write`, so normal successful writes include a file sync. The low-level `Log.Read` API exists, but `KV.Open` does not call it.

### Restart behavior

The current engine does not replay the WAL. `KV.Open` resets `keys` and `vals` to empty slices before opening `store.wal` (`internal/kv/store.go:18-24`). Existing log records remain on disk and future writes append to them, but the in-memory index is not rebuilt.

`DB.Open` also resets `Tables` to a new map and then opens the KV store (`internal/db/db.go:17-20`). Although `execCreateTable` writes schemas as `@schema_<table>` KV records (`internal/exec/exec.go:117-148`), those records are not visible after reopening because the KV index is empty and schema replay is absent.

Therefore, a restart/reopen benchmark cannot currently measure recovery. The observable implementation behavior is that WAL bytes survive, append-after-reopen works at the WAL layer, but the storage engine does not recover its live key/value state.

### SSTable serialization status

There is no implemented SSTable serializer, reader, index, block format, compaction path, or Bloom filter in the current storage engine. `internal/sstables/sortedfile.go` declares `SortedFile`, `SortedKV`, and `SortedKVIter`, but `CreateFromSorted` has no body and is not connected to `internal/kv.KV`. SSTable benchmarks must therefore be added only after that functionality exists; they are not current benchmark targets.

## 6. Available Benchmark Targets

All signatures below exist in the current source. They are suitable for `testing.B` unless noted otherwise.

### Direct KV operations

| Benchmark target | Signature and path | Measures | Mutates state | Setup / cleanup |
| --- | --- | --- | --- | --- |
| New insert | `(*KV).Set` in `internal/kv/store.go:105-109`, using a new key | Binary search, WAL encode/write/fsync, and sorted-slice insertion | Yes | Open in a temporary working directory. Use stable unique keys. Close the store after the run. |
| Mode-specific insert | `(*KV).SetEx` in `internal/kv/store.go:63-103` with `ModeInsert` | Same as insert, while enforcing no duplicate | Yes on accepted inserts | Use unique keys. Do not mix rejected duplicates into the throughput result unless measuring rejection separately. |
| Existing-key upsert/update | `(*KV).Set` or `(*KV).SetEx` with `ModeUpdate` | Binary search, WAL encode/write/fsync, and value replacement | Yes | Preload keys outside the timer. Use existing keys and stable values. Cardinality stays constant. |
| Existing-key delete | `(*KV).Del` in `internal/kv/store.go:111-134` | Binary search, tombstone WAL write/fsync, and slice deletion/shift | Yes | Preload keys outside the timer. For comparable fixed-size batches, use a fresh store per dataset or explicitly measure the shrinking dataset. |
| Existing-key point lookup | `(*KV).Get` in `internal/kv/store.go:38-51` | Binary search and value return | No | Preload a fixed dataset outside the timer. Consume the returned value so the compiler cannot discard the call. |
| Missing-key point lookup | `(*KV).Get` with a key not in the dataset | Failed binary search and error/boolean path | No | Preload fixed data and use missing keys outside its range. Do not accidentally generate a duplicate existing key. |
| Initial seek | `(*KV).Seek` in `internal/kv/iterator.go:14-17` | Lower-bound binary search and iterator construction | No | Preload fixed data. Consume or use the returned iterator. |
| Full low-level iteration | `(*KV).Seek`, then `KVIterator.Valid/Key/Val/Next` in `internal/kv/iterator.go:14-35` | Sequential traversal over slice-backed sorted data | No | Preload once. Start at the minimum key. Keep validation outside the timed setup but consume keys/values in the timed loop. |
| Ascending range scan | `(*KV).Range` in `internal/kv/range.go:47-65` | Initial lower-bound search plus sequential bounded traversal | No | Preload once. Specify range cardinality separately from total dataset size. |
| Descending range scan | `(*KV).Range(..., true)` | Initial seek/adjustment plus reverse sequential traversal | No | Preload once. Use equivalent bounds to the ascending case. |

### Typed row operations

| Benchmark target | Signature and path | Measures | Mutates state | Setup / cleanup |
| --- | --- | --- | --- | --- |
| Row insert | `(*DB).Insert` in `internal/db/db.go:89-96` | Row validation, key/value encoding, KV insert, WAL fsync | Yes | Open a fresh DB in a temporary directory. Reuse a schema but use stable rows. |
| Row upsert | `(*DB).Upsert` in `internal/db/db.go:98-105` | Row validation/encoding plus existing or new KV upsert | Yes | Separate new-key and existing-key cases. |
| Row update | `(*DB).Update` in `internal/db/db.go:107-114` | Row validation/encoding plus existing-key WAL replacement/fsync | Yes | Preload rows. Keep primary keys unchanged and update a non-primary value. |
| Row delete | `(*DB).Delete` in `internal/db/db.go:116-123` | Row validation/key encoding plus KV tombstone and deletion | Yes | Preload rows. Use a fresh DB for fixed-size delete batches. |
| Typed point lookup | `(*DB).Select` in `internal/db/db.go:63-87` | Row validation/key encoding, KV binary search, and value decode | No | Pass a schema directly to avoid measuring schema-cache lookup. Preload outside timer. |
| Typed seek | `(*DB).Seek` in `internal/db/iterator.go:65-85` | Key encoding, KV lower-bound search, row iterator construction, and first decode | No | Preload rows and use a key row. |
| Typed range scan | `(*DB).Range` in `internal/db/range.go:32-54` and `RowIterator` in `internal/db/iterator.go:25-62` | Boundary encoding, lower-bound search, per-row key/value decoding, and row reuse | No | Preload once. Benchmark ascending and descending DB range cases separately if both are needed; the DB row iterator itself only exposes `Next`. |
| Full typed iteration | `DB.Range` covering one table, then `RowIterator.Valid/Row/Next` | Full table traversal plus typed row decoding | No | Preload one table. Use table-bounded range boundaries rather than scanning unrelated raw KV keys. |

### Serialization targets

| Benchmark target | Signature and path | Measures | Mutates state | Setup / cleanup |
| --- | --- | --- | --- | --- |
| WAL entry encoding | `(*wal.Entry).Encode() []byte` in `internal/wal/entry.go:21-36` | Record allocation, length encoding, copying, and CRC32 | No | Construct stable key/value byte slices outside the timer. Consume the returned encoded bytes. |
| WAL entry decoding | `(*wal.Entry).Decode(io.Reader) error` in `internal/wal/entry.go:39-90` | Header reads, key/value allocations, copying, and CRC32 validation | Mutates the destination `Entry` | Pre-encode a record into a `bytes.Reader` or equivalent per iteration. Reset the reader outside or inside the timed section depending on whether reader setup is part of the intended measurement. |
| WAL write | `(*wal.Log).Write(*Entry) error` in `internal/wal/log.go:47-54` | Encode, append, filesystem write, and per-record fsync | Yes, file state | Use a temporary log path and close it after the benchmark. This is I/O-sensitive and should be labeled separately from in-memory operations. |

There is no current full KV snapshot serializer/deserializer and no SSTable serializer/deserializer to benchmark.

### Allocation and memory measurements

Use `b.ReportAllocs()` for allocation counts and `-benchmem` for `B/op` and `allocs/op`. The likely allocation sources are visible in source:

- `wal.Entry.Encode` allocates a complete record (`internal/wal/entry.go:22`).
- `wal.Entry.Decode` allocates header, key, value, and checksum-validation buffers (`internal/wal/entry.go:41-82`).
- `Row.EncodeKey`, `Row.EncodeVal`, and `Cell.EncodeVal` build encoded byte slices (`internal/cells/row.go:29-61`, `internal/cells/cell.go:155-176`).
- `DB.Seek` and `DB.Range` allocate a row iterator and a row (`internal/db/iterator.go:74-79`, `internal/db/range.go:42-47`).
- String primary-key decoding appends decoded bytes (`internal/cells/cell.go:118-152`).
- `KV.Get`, `KVIterator` movement, and direct `KVIterator.Key/Val` contain no explicit per-call allocation, although the benchmark must verify compiler/runtime behavior.

`ReportAllocs` does not report retained live dataset memory. For memory consumption, preload a fixed dataset outside the timed section, force a measurement after setup with `runtime.ReadMemStats`, and record heap/live-object data separately from operation latency. The key/value slice headers, encoded key/value backing arrays, WAL file size, and allocator overhead all contribute to the resident footprint; the source does not expose a store size or memory accounting API.

## 7. Recommended Benchmark Matrix

### Dataset profiles

Use the existing typed-row fixtures as the primary realistic profile rather than inventing a new schema:

```text
table: users
columns: id INT, tenant STRING, name STRING
primary key: id
```

With `id` as the only primary key and table name `users`:

- Encoded key is approximately 16 bytes: `users\x00` (6), type byte (1), sortable int64 (8), and final terminator (1).
- With `tenant="acme"` and `name="user"`, encoded value is 18 bytes: each string is one type byte, a four-byte length, and the string bytes.
- The existing tests use the same shape with values such as `acme`, `Ada`, `Grace`, and `user` (`internal/db/db_test.go:22-31`, `internal/exec/exec_test.go:229-253`).

Use this as the default `users/int64-key/short-string-values` profile. Add a second existing-shape profile for the composite `events` key from `internal/exec/exec_test.go:384-408`:

- `bucket INT, seq INT` primary key and `name="event"` value.
- The encoded key is approximately 26 bytes for `events` with two int64 key cells and terminators: `events\x00` (7), two type-plus-int64 cells (18), and the final terminator (1).
- The encoded value is 10 bytes for the `event` string.

For direct `internal/kv` benchmarks, the implementation accepts arbitrary byte slices. Use fixed, explicitly named profiles rather than silently relying on the tiny test keys (`"a"`, `"b"`, `"name"`):

- `raw-keys-16/raw-values-32`, to approximate the encoded row profile while isolating KV mechanics.
- `raw-keys-32/raw-values-256`, to expose copy, WAL record-size, and memory effects with larger payloads.

The exact byte lengths should be reported in benchmark names or fixture constants. There is no repository-wide key/value size constant to reuse.

### Dataset sizes

Run the following cardinalities for the primary profile:

| Size | Recommendation | Reason |
| ---: | --- | --- |
| 1K | Required smoke baseline | Fast local iteration and correctness checks. |
| 10K | Required | Shows ordinary slice shifting and lookup behavior without long runs. |
| 100K | Required | First useful scale for growth and range-scan comparisons. |
| 500K | Recommended long local run | Exposes the cost of large sorted-slice shifts and resident memory. |
| 1M | Optional extended run | Run only as a separate long benchmark because each successful write fsyncs and new-key insertion can shift a large tail. |

The 1M case is practical only if the machine and benchmark time budget support the WAL fsync workload. It should not be part of every edit/test cycle.

### Insertion order dimensions

For every insertion benchmark at 10K and above, use at least these patterns:

- Ascending keys: inserts land at the end of the sorted slices after the initial capacity growth, so tail shifting is minimized.
- Descending keys: inserts land at the front and shift nearly the complete existing dataset.
- Deterministic random permutation: produces a representative distribution of insertion positions without making runs irreproducible.

The data structure is sensitive to insertion order because `slices.Insert` shifts the tail. The WAL path is the same for each order, so the difference primarily exposes the in-memory sorted-slice maintenance cost.

For deletes, use the corresponding position patterns: delete from the end, delete from the front, and delete a deterministic random permutation. Updates of existing keys do not alter key order or cardinality and should use a separate stable-key workload.

### Read and scan setup

Preload the complete dataset before timing point lookups and scans. Use `b.StopTimer`/`b.StartTimer` around setup or perform setup before `b.ResetTimer`. Use `b.ResetTimer()` only after the store is open, records are loaded, and the key/query fixtures are prepared.

For reads, use a fixed dataset for the entire measured section. For each dataset size, use a fresh `KV` or `DB` instance and a fresh temporary directory so the WAL from one sub-benchmark cannot affect another. Do not reopen the same `KV` and assume it recovers; replay is not implemented.

For range scans, vary both total dataset size and result size:

- 1 row, to approximate a narrow range.
- 100 rows, to measure short sequential scans.
- 1K rows, to expose per-row iterator/decode cost.
- Full table or full KV range, to measure complete traversal.

Use both ascending and descending low-level ranges. At the DB layer, compare a direct `DB.Range` scan with a full table-bounded range; the row iterator's movement is forward only even when the underlying low-level iterator can move backward.

### Proposed matrix

The following names are proposed benchmark cases, not implemented benchmarks.

| Benchmark name | Operation | Dataset | Workload pattern | Setup outside timed section | Metrics |
| --- | --- | ---: | --- | --- | --- |
| `BenchmarkKVSetNew/1K/{asc,desc,random}` | New `KV.Set` | 1K writes | Unique raw keys in specified order | Fresh temp directory and open store; prebuild stable key/value slices | `ns/op`, `B/op`, `allocs/op`, WAL bytes, writes/sec; `SetBytes` with key+value or full WAL record bytes |
| `BenchmarkKVSetNew/10K/{asc,desc,random}` | New `KV.Set` | 10K writes | Same | Same | Same |
| `BenchmarkKVSetNew/100K/{asc,desc,random}` | New `KV.Set` | 100K writes | Same | Same | Same |
| `BenchmarkKVSetNew/500K/{asc,desc,random}` | New `KV.Set` | 500K writes | Same | Same | Same |
| `BenchmarkKVSetNew/1M/{asc,desc,random}` | New `KV.Set` | 1M writes | Optional long run | Same | Same |
| `BenchmarkKVUpdateExisting/{1K,10K,100K,500K}` | Existing-key `KV.SetEx(..., ModeUpdate)` | Fixed preloaded size | Sequential and deterministic random key selection | Preload and reset timer; stable replacement values | `ns/op`, fsync-inclusive throughput, `B/op`, `allocs/op`, WAL bytes |
| `BenchmarkKVDeleteExisting/{1K,10K,100K,500K}` | Existing-key `KV.Del` | Fixed delete batch | End, front, deterministic random | Fresh preloaded instance per dataset/batch | `ns/op`, deletes/sec, `B/op`, `allocs/op`, WAL bytes |
| `BenchmarkKVGetExisting/{1K,10K,100K,500K,1M}` | `KV.Get` | Fixed preloaded size | Sequential and random existing keys | Preload outside timer; consume returned value | `ns/op`, `B/op`, `allocs/op` |
| `BenchmarkKVGetMissing/{1K,10K,100K,500K,1M}` | `KV.Get` | Fixed preloaded size | Missing keys below, between, and above stored keys | Preload and precompute missing keys | `ns/op`, `B/op`, `allocs/op` |
| `BenchmarkKVSeek/{1K,10K,100K,500K,1M}` | `KV.Seek` | Fixed preloaded size | Existing and insertion-point keys | Preload and precompute seek keys | `ns/op`, `B/op`, `allocs/op` |
| `BenchmarkKVRange/{1K,10K,100K,500K}` | `KV.Range` | Fixed preloaded size | 1, 100, 1K, and full-result ranges; asc/desc | Preload and precompute bounds | `ns/op`, `B/op`, `allocs/op`, rows/sec, bytes scanned |
| `BenchmarkKVFullIteration/{1K,10K,100K,500K,1M}` | `KV.Seek` plus `Valid/Key/Val/Next` | Fixed preloaded size | Full sequential traversal | Preload; start iterator after timer or construct it before timer depending on whether seek is included | `ns/op`, `B/op`, `allocs/op`, entries/sec, bytes traversed |
| `BenchmarkDBInsert/{1K,10K,100K}` | `DB.Insert` | Fixed write batch | Ascending and random primary keys | Fresh DB, schema and rows prepared before timing | `ns/op`, WAL bytes, `B/op`, `allocs/op`, rows/sec |
| `BenchmarkDBSelectExisting/{1K,10K,100K,500K}` | `DB.Select` | Fixed preloaded size | Sequential and random primary keys | Preload and prepare key rows | `ns/op`, `B/op`, `allocs/op` |
| `BenchmarkDBSelectMissing/{1K,10K,100K,500K}` | `DB.Select` | Fixed preloaded size | Missing primary keys | Preload and prepare missing key rows | `ns/op`, `B/op`, `allocs/op` |
| `BenchmarkDBUpdateExisting/{1K,10K,100K}` | `DB.Update` | Fixed preloaded size | Existing rows with changed non-PK value | Preload and prepare replacement rows | `ns/op`, fsync-inclusive throughput, `B/op`, `allocs/op` |
| `BenchmarkDBDeleteExisting/{1K,10K,100K}` | `DB.Delete` | Fixed delete batch | End/front/random PK order | Fresh preloaded DB for each batch | `ns/op`, `B/op`, `allocs/op` |
| `BenchmarkDBRange/{1K,10K,100K,500K}` | `DB.Range` + `RowIterator` | Fixed preloaded table | 1, 100, 1K, and full-table rows | Preload and precompute `RangeReq` | `ns/op`, rows/sec, `B/op`, `allocs/op`, bytes decoded |
| `BenchmarkWALEncode/{short,large}` | `wal.Entry.Encode` | N/A | Fixed existing row and larger raw profile | Prebuild entry slices | `ns/op`, `B/op`, `allocs/op`, encoded bytes/op |
| `BenchmarkWALDecode/{short,large}` | `wal.Entry.Decode` | N/A | Fixed encoded record | Prebuild encoded bytes | `ns/op`, `B/op`, `allocs/op` |
| `BenchmarkWALWrite/{short,large}` | `wal.Log.Write` | N/A | Append records to a temporary WAL | Open a fresh log path; separate run per profile | `ns/op`, `B/op`, `allocs/op`, records/sec, bytes/sec, fsync-inclusive latency |

For benchmarks that perform a fixed batch of N writes or deletes, the setup must reset the state between measured batches. Otherwise Go's adaptive `b.N` repetitions will silently grow or shrink the dataset and invalidate the requested cardinality. A batch benchmark can use `b.StopTimer`/`b.StartTimer` for reset/setup and `b.ResetTimer` after the batch is ready; the exact batch-control convention should be kept identical before and after SSTable implementation.

Use `b.SetBytes` only where the denominator is meaningful. For raw writes and WAL operations, record bytes or key+value bytes are meaningful. For point lookups, a bytes/op denominator is less useful; report operations/sec instead. For scans, set bytes to the logical key+value bytes consumed if the benchmark deliberately consumes each entry.

## 8. Potential Bottlenecks

### Confirmed implementation characteristics

- The live index is two sorted `[][]byte` slices (`internal/kv/store.go:12-16`).
- Point lookups and seek initialization use binary search (`internal/kv/store.go:40-44`, `internal/kv/iterator.go:15`).
- New-key insertion uses `slices.Insert`, which shifts the tail of both slices (`internal/kv/store.go:98-99`).
- Existing-key deletion uses `slices.Delete`, which shifts the tail of both slices (`internal/kv/store.go:129-130`).
- Every accepted Set and existing-key Del writes and fsyncs a WAL record before changing the in-memory index (`internal/kv/store.go:86-100`, `121-130`, and `internal/wal/log.go:47-54`).
- WAL record encoding allocates a complete record for every write (`internal/wal/entry.go:21-36`).
- Typed row operations allocate/build encoded keys and values (`internal/cells/row.go:29-61`).
- Typed range scans decode every key and value into a reused row (`internal/db/iterator.go:42-62`).
- String primary-key decoding appends bytes and can allocate per decoded key (`internal/cells/cell.go:118-152`).
- The WAL grows append-only. There is no compaction, truncation, SSTable flush, or recovery replay in the current code.
- There is no synchronization or concurrency control in the storage engine.

### Potential bottlenecks to verify with measurements

- Per-operation `fp.Sync()` may dominate successful write and delete latency, especially for small records.
- Random or descending insertion may be dominated by copying/shifting `O(N)` slice elements.
- Front/random deletion may show the analogous tail-shift cost.
- WAL record allocation and CRC32 computation may be visible in `allocs/op` and CPU time for small writes.
- Larger values may shift the bottleneck toward record allocation, file I/O, and filesystem throughput.
- Typed DB reads may be slower than direct KV reads because of key encoding and value decoding.
- Typed scans with string primary keys may allocate more than integer-primary-key scans.
- Full scans may be dominated by row decoding rather than iterator movement, because low-level `Next` is only an integer increment/decrement.
- Resident memory may grow with the number and byte length of stored keys and values, while the WAL independently grows with every historical write, update, and tombstone.
- The absence of WAL replay means restart time and recovery throughput cannot currently be benchmarked as storage-engine behavior.

These are hypotheses from the implementation. They are not measured performance claims.

## 9. Missing Functionality / Limitations

- WAL replay into `KV.keys` and `KV.vals` is not implemented. Reopening does not rebuild the live index (`internal/kv/store.go:18-24`).
- Database schema recovery is not implemented for the same reason, even though schemas are written as KV records by `execCreateTable` (`internal/exec/exec.go:117-148`).
- There is no implemented SSTable writer or reader. `internal/sstables/sortedfile.go:10` declares `CreateFromSorted` without a body, and the package currently prevents `go test ./...` from building.
- There is no SSTable point lookup, SSTable range scan, compaction, or Bloom filter.
- There is no store-level size, WAL-size, memory-usage, or operation-statistics API. Memory consumption must be measured externally or with benchmark instrumentation.
- There is no snapshot or copy-on-write iterator behavior. Iterators should not be benchmarked concurrently with mutation.
- There is no concurrency control. Concurrent benchmark modes would measure data races/undefined behavior rather than supported functionality.
- Low-level `KV.Get` returns the internal value slice directly; callers can mutate stored values through the returned slice.
- Low-level `KV.SetEx` stores caller-provided key and value slices directly; caller mutation after a write can change the stored data or ordering assumptions.
- The low-level range iterator has `Prev`, but `RangedKVIter` exposes only `Next`; the DB `KVReader` and `RowIterator` also expose only forward movement.
- SQL `SELECT` materializes all result rows in `execSelect` by appending to an output slice (`internal/exec/exec.go:293-309`). It is not a streaming storage benchmark.
- SQL `INSERT` performs a `Select` existence check before `DB.Insert` (`internal/exec/exec.go:312-335`), so SQL insert throughput includes an extra read and should not be compared directly with `KV.Set` or `DB.Insert`.
- The current implementation is package-internal rather than a stable external public API. Benchmark files should stay close to the package they measure.

## 10. Suggested Benchmark File Structure

Keep benchmarks in the package that owns the operation so they can measure the actual implementation without adding production APIs:

```text
internal/
  kv/
    kv_bench_test.go       # Set, SetEx, Del, Get, Seek, KVIterator, KV.Range
  db/
    db_bench_test.go       # DB CRUD, DB.Seek, DB.Range, RowIterator
  wal/
    wal_bench_test.go      # Entry.Encode/Decode and Log.Write
  cells/
    cells_bench_test.go    # Optional isolated key/value and row encoding/decoding
```

Recommended package declarations:

- Use `package kv` for `internal/kv/kv_bench_test.go` if the benchmark needs package-local helpers or direct control over implementation fixtures. The measured APIs themselves are exported within the internal package.
- Use `package db` for `internal/db/db_bench_test.go` to reuse schema/row helpers without crossing package boundaries.
- Use `package wal` for `internal/wal/wal_bench_test.go` to benchmark `Entry` and `Log` directly.
- Use `package cells` for isolated serialization benchmarks if those numbers are useful independently of DB operations.

Do not put the storage benchmarks under `cmd/kvstore`; `cmd/kvstore/main.go` only demonstrates one set/get/delete sequence and would add no useful reusable benchmark fixture. Do not use the SQL executor for the storage baseline unless a separate end-to-end SQL benchmark is explicitly desired.

Every stateful benchmark should use a temporary working directory because `KV.Open` hard-codes `store.wal` (`internal/kv/store.go:22`). Open and close the store/log in setup and cleanup. Keep setup, dataset generation, schema construction, and fixture allocation outside the timed section. Use:

```go
b.ReportAllocs()
b.StopTimer()
// Open, preload, and prepare keys/bounds here.
b.StartTimer()
b.ResetTimer()
```

Use `b.StopTimer`/`b.StartTimer` around any per-batch reset required for stateful writes or deletes. Keep the same timing boundary in the pre-SSTable and post-SSTable benchmark versions so the comparison remains valid.

## Verification Notes

At inspection time:

- Targeted `go test` passed for `internal/cells`, `internal/db`, `internal/exec`, `internal/kv`, `internal/parser`, and `internal/wal`.
- `go test ./...` failed for `internal/sstables` because `CreateFromSorted` has a missing function body in the pre-existing untracked scaffold.
- `go vet ./...` produced no vet diagnostics before the SSTable compile issue was considered by the toolchain.
- No implementation files were changed for this report.
