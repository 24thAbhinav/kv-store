# Benchmarks

Benchmarks for the low-level KV engine live in this package:

| File | Benchmarks |
| --- | --- |
| `ops_bench_test.go` | `BenchmarkRead`, `BenchmarkWrite`, `BenchmarkScan` (documented here) |
| `kv_bench_test.go` | Pre-existing micro-benchmarks (`BenchmarkKVSetNew`, `BenchmarkKVGetExisting`, `BenchmarkKVGetMissing`, `BenchmarkKVRange`, `BenchmarkKVUpdateExisting`, `BenchmarkKVDeleteExisting`); unchanged |

The `internal/db` and `internal/exec` layers are not benchmarked here: they add
row encoding and SQL parsing on top of the storage path measured below.

## Running

```bash
# Everything (unit tests and every benchmark in every package)
go test -bench=. -benchmem ./...

# One benchmark group at a time
go test -bench=BenchmarkRead -benchmem ./...
go test -bench=BenchmarkWrite -benchmem ./...
go test -bench=BenchmarkScan -benchmem ./...

# Skip unit tests and only run benchmarks
go test -run='^$' -bench=. -benchmem ./...
```

Useful flags:

- `-benchtime=10s` (or `-count=3`) for more stable numbers; `-benchtime=1x`
  runs each benchmark once.
- `-short` skips the million-record read/scan cases.
- `-timeout 60m` for an unfiltered run: the pre-existing `kv_bench_test.go`
  write benchmarks perform 100,000 durable writes per iteration (roughly seven
  minutes each on the machine used below), so `-bench=.` can exceed Go's
  default 10-minute test timeout.

## What each benchmark measures

### BenchmarkRead

Point lookups through `KV.Get` (MemTable search, merged iterator, deleted-key
filter). The dataset is populated before timing starts; only `Get` and a
correctness check run inside the timed loop.

| Name | Lookup |
| --- | --- |
| `BenchmarkRead/<size>/memtable/existing` | Keys that are present, random lookup order |
| `BenchmarkRead/<size>/memtable/missing` | Keys that are absent (`ErrKeyNotFound`), random lookup order |
| `BenchmarkRead/<size>/sstable/existing` | Same, with the dataset in a single SSTable instead of the MemTable |
| `BenchmarkRead/<size>/sstable/missing` | Same |

Sizes: 1K, 10K, 100K, 1M records. SSTable variants run up to 100K (see
[Limitations](#limitations)).

### BenchmarkWrite

One `KV.SetEx` per iteration, including the existence check, WAL
serialization, `write(2)` + `fsync(2)`, and the sorted-array update.

| Name | Mode | Keys |
| --- | --- | --- |
| `BenchmarkWrite/<size>/insert` | `ModeInsert` | A fresh unique key every iteration |
| `BenchmarkWrite/<size>/upsert-new` | `ModeUpsert` | A fresh unique key every iteration |
| `BenchmarkWrite/<size>/update` | `ModeUpdate` | Existing keys, random order |
| `BenchmarkWrite/<size>/upsert-existing` | `ModeUpsert` | Existing keys, random order |

Sizes: 1K, 10K, 100K preloaded records. A fresh store is opened for every
benchmark round, so the WAL never carries state between rounds.

### BenchmarkScan

A full-table scan through `KV.Range`, visiting every record and consuming each
key and value. `records/op` reports how many records one scan visited.

| Name | Direction |
| --- | --- |
| `BenchmarkScan/<size>/memtable/forward` | Ascending |
| `BenchmarkScan/<size>/memtable/reverse` | Descending |
| `BenchmarkScan/<size>/sstable/forward` | Ascending, over one SSTable |
| `BenchmarkScan/<size>/sstable/reverse` | Descending, over one SSTable |

Sizes: 1K, 10K, 100K, 1M records for the MemTable; up to 100K for SSTables.

## Fixtures and dataset sizes

- Keys are `k%015d` (16 bytes), values `v%031d` (32 bytes), missing keys
  `m%015d`. Generation is deterministic.
- Read/scan sizes: 1,000 / 10,000 / 100,000 / 1,000,000.
- Write sizes: 1,000 / 10,000 / 100,000.
- SSTable variants: up to 100,000.
- A million-record preload holds roughly 100-150 MB (parallel key/value slice
  headers plus the 16-byte keys and 32-byte values). `-short` skips those
  cases.

## How state is prepared

- **MemTable read/scan fixtures** are pushed directly into the MemTable
  (`KV.mem`) without touching the WAL. This isolates the read path from
  insertion cost, and data generation happens outside the timed section.
- **SSTable fixtures** are written with the production serializer
  (`SortedFile.CreateFromSorted`) and attached as the only storage level.
  Going through the WAL and `Compact()` instead would cost one fsync per
  record (minutes for 100K records) and would measure setup, not reads.
- **Write fixtures** open a real store in a temporary directory (WAL and
  metadata files included) and preload the dataset into the MemTable directly.
  Every timed write is durable and hits the real filesystem.
- Unique insert keys start with `z` and therefore sort after the fixture data,
  so inserts append at the end of the sorted array. Inserting into the middle
  is O(N) in the sorted array and is already covered by the legacy
  `BenchmarkKVSetNew` random-order case.
- Setup is excluded with `b.StopTimer()`; timed loops are bracketed by
  `b.ResetTimer()` / `b.StartTimer()` and closed with `b.StopTimer()`.
- Every lookup/scan result is checked for correctness and folded into a
  package-level sink so the compiler cannot eliminate the work.

## Interpreting the output

```
BenchmarkRead/100K/memtable/existing-8   3154376   376.2 ns/op   127.59 MB/s   160 B/op   4 allocs/op
```

- `3154376` - iterations (`b.N`) that ran in the final timed round.
- `ns/op` - average wall time of one operation (one `Get`, one `SetEx`, or one
  full scan), in nanoseconds.
- `MB/s` - payload throughput derived from `b.SetBytes`: key+value bytes for
  reads, WAL record bytes for writes, scanned key+value bytes for scans.
- `records/op` - (scans only) records visited per scan.
- `B/op` - heap bytes allocated per operation.
- `allocs/op` - heap allocations per operation.

`B/op` and `allocs/op` describe allocation pressure, not data size: a scan of
1M records with `5 allocs/op` allocates five times per *scan*, while an SSTable
scan allocates twice per *record*.

## Results

Recorded 2026-12-09 on Apple M2 (arm64), macOS, Go 1.27.4. Numbers are
machine- and filesystem-specific; rerun locally. Raw output is kept in
`benchmarks/results/ops-bench.txt`.

```
goos: darwin
goarch: arm64
pkg: kvstore/internal/kv
cpu: Apple M2
BenchmarkRead/1K/memtable/existing-8         	 6904276	       171.7 ns/op	 279.51 MB/s	     160 B/op	       4 allocs/op
BenchmarkRead/1K/memtable/missing-8          	12672117	        94.14 ns/op	     160 B/op	       4 allocs/op
BenchmarkRead/1K/sstable/existing-8          	   64138	     18440 ns/op	   2.60 MB/s	     814 B/op	      27 allocs/op
BenchmarkRead/1K/sstable/missing-8           	   78027	     15744 ns/op	     720 B/op	      24 allocs/op
BenchmarkRead/10K/memtable/existing-8        	 5262955	       229.6 ns/op	 209.09 MB/s	     160 B/op	       4 allocs/op
BenchmarkRead/10K/memtable/missing-8         	10189254	       117.0 ns/op	     160 B/op	       4 allocs/op
BenchmarkRead/10K/sstable/existing-8         	   48099	     25889 ns/op	   1.85 MB/s	     977 B/op	      34 allocs/op
BenchmarkRead/10K/sstable/missing-8          	   53556	     23588 ns/op	     912 B/op	      32 allocs/op
BenchmarkRead/100K/memtable/existing-8       	 3154376	       376.2 ns/op	 127.59 MB/s	     160 B/op	       4 allocs/op
BenchmarkRead/100K/memtable/missing-8        	 8442315	       134.5 ns/op	     160 B/op	       4 allocs/op
BenchmarkRead/100K/sstable/existing-8        	   38686	     30746 ns/op	   1.56 MB/s	    1137 B/op	      41 allocs/op
BenchmarkRead/100K/sstable/missing-8         	   43906	     27294 ns/op	    1056 B/op	      38 allocs/op
BenchmarkRead/1M/memtable/existing-8         	 1530327	       796.1 ns/op	  60.30 MB/s	     160 B/op	       4 allocs/op
BenchmarkRead/1M/memtable/missing-8          	 4024297	       293.9 ns/op	     160 B/op	       4 allocs/op
BenchmarkWrite/1K/insert-8                   	     562	   2690716 ns/op	   0.02 MB/s	     373 B/op	       5 allocs/op
BenchmarkWrite/1K/upsert-new-8               	     554	   2596140 ns/op	   0.02 MB/s	     375 B/op	       5 allocs/op
BenchmarkWrite/1K/update-8                   	     506	   2668964 ns/op	   0.02 MB/s	     224 B/op	       5 allocs/op
BenchmarkWrite/1K/upsert-existing-8          	     483	   2641913 ns/op	   0.02 MB/s	     224 B/op	       5 allocs/op
BenchmarkWrite/10K/insert-8                  	     567	   2472429 ns/op	   0.03 MB/s	     224 B/op	       5 allocs/op
BenchmarkWrite/10K/upsert-new-8              	     583	   2454260 ns/op	   0.03 MB/s	     224 B/op	       5 allocs/op
BenchmarkWrite/10K/update-8                  	     614	   2470987 ns/op	   0.02 MB/s	     224 B/op	       5 allocs/op
BenchmarkWrite/10K/upsert-existing-8         	     613	   2488639 ns/op	   0.02 MB/s	     224 B/op	       5 allocs/op
BenchmarkWrite/100K/insert-8                 	     596	   2586642 ns/op	   0.02 MB/s	     224 B/op	       5 allocs/op
BenchmarkWrite/100K/upsert-new-8             	     633	   2528348 ns/op	   0.02 MB/s	     224 B/op	       5 allocs/op
BenchmarkWrite/100K/update-8                 	     580	   2601661 ns/op	   0.02 MB/s	     224 B/op	       5 allocs/op
BenchmarkWrite/100K/upsert-existing-8        	     601	   2501726 ns/op	   0.02 MB/s	     224 B/op	       5 allocs/op
BenchmarkScan/1K/memtable/forward-8          	   13806	     87970 ns/op	 545.64 MB/s	      1000 records/op	     208 B/op	       5 allocs/op
BenchmarkScan/1K/memtable/reverse-8          	   14208	     84569 ns/op	 567.58 MB/s	      1000 records/op	     208 B/op	       5 allocs/op
BenchmarkScan/1K/sstable/forward-8           	     642	   1860749 ns/op	  25.80 MB/s	      1000 records/op	   48816 B/op	    2027 allocs/op
BenchmarkScan/1K/sstable/reverse-8           	     643	   1913896 ns/op	  25.08 MB/s	      1000 records/op	   48816 B/op	    2027 allocs/op
BenchmarkScan/10K/memtable/forward-8         	    1371	    840209 ns/op	 571.29 MB/s	     10000 records/op	     208 B/op	       5 allocs/op
BenchmarkScan/10K/memtable/reverse-8         	    1432	    872006 ns/op	 550.45 MB/s	     10000 records/op	     208 B/op	       5 allocs/op
BenchmarkScan/10K/sstable/forward-8          	      63	  18635343 ns/op	  25.76 MB/s	     10000 records/op	  481008 B/op	   20035 allocs/op
BenchmarkScan/10K/sstable/reverse-8          	      63	  20151848 ns/op	  23.82 MB/s	     10000 records/op	  480960 B/op	   20033 allocs/op
BenchmarkScan/100K/memtable/forward-8        	     136	   8754832 ns/op	 548.27 MB/s	    100000 records/op	     208 B/op	       5 allocs/op
BenchmarkScan/100K/memtable/reverse-8        	     139	   8987707 ns/op	 534.06 MB/s	    100000 records/op	     208 B/op	       5 allocs/op
BenchmarkScan/100K/sstable/forward-8         	       6	 189257889 ns/op	  25.36 MB/s	    100000 records/op	 4801170 B/op	  200041 allocs/op
BenchmarkScan/100K/sstable/reverse-8         	       6	 185400139 ns/op	  25.89 MB/s	    100000 records/op	 4801152 B/op	  200041 allocs/op
BenchmarkScan/1M/memtable/forward-8          	      13	  86492785 ns/op	 554.96 MB/s	   1000000 records/op	     208 B/op	       5 allocs/op
BenchmarkScan/1M/memtable/reverse-8          	      13	  86834984 ns/op	 552.77 MB/s	   1000000 records/op	     208 B/op	       5 allocs/op
```

## Observations

- **Writes are fsync-bound.** Every mode costs about 2.5 ms/op regardless of
  dataset size or insert/update/upsert, i.e. roughly 400 writes/s. The WAL
  write path (`internal/wal/log.go`) calls `fp.Sync()` per entry, which
  dominates serialization and index maintenance. `MB/s` is correspondingly
  tiny; it is not a measure of encoding throughput.
- **MemTable reads allocate 4 times per `Get`** (160 B) at every size,
  including hits: `KV.Seek` builds a levels slice, a merged iterator, a sorted
  array iterator, and a deleted-filter wrapper per call.
- **SSTable reads are two orders of magnitude slower than MemTable reads**
  (18-31 us vs 0.17-0.8 us) with 24-41 allocs/op. `SortedFile.Seek` binary
  searches by calling `index()` for every probe, and `index()` performs
  several `ReadAt` calls and allocates fresh key *and* value slices each time.
  There is no block cache or sparse index.
- **SSTable scans allocate twice per record** (200,041 allocs for 100K
  records) for the same reason, running at ~25 MB/s versus ~550 MB/s from the
  MemTable, whose iterator allocates a constant 5 times per scan.
- **Hit and miss read numbers are not directly comparable.** Hit benchmarks
  also verify the full 32-byte value; miss benchmarks only check the error and
  return early.
- Write `B/op` is slightly higher at 1K (`373-375`) than at 10K/100K (`224`)
  because amortized growth of the sorted array's three parallel slices lands
  in the measured window more often.

## Limitations

- Single-threaded: the store does not support concurrent access.
- Write numbers depend on filesystem and disk behavior (APFS on the machine
  above); treat them as durability cost, not CPU cost.
- SSTable-backed read/scan variants stop at 100K because SSTable construction
  is I/O-bound and would dominate the run at 1M; million-record coverage is
  MemTable-only.
- Insert keys sort after the fixture keys, so inserts append at the sorted
  array's tail (see above).
- Fixed key (16 B) and value (32 B) sizes; one process, sequential execution.
- Results are machine-specific and can vary with filesystem cache state.
