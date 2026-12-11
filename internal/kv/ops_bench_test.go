package kv

import (
	"bytes"
	"fmt"
	"path/filepath"
	"testing"

	"kvstore/internal/sstables"
)

// benchmarkSSTableMaxSize caps the disk-backed variants. Building an SSTable
// is I/O bound (one write per record plus one per index slot), so larger sizes
// would spend most of their time in setup.
const benchmarkSSTableMaxSize = 100_000

var (
	benchmarkReadSizes = []int{1_000, 10_000, 100_000, 1_000_000}
	benchmarkScanSizes = []int{1_000, 10_000, 100_000, 1_000_000}
	// Writes pay an fsync per operation, so setup and runtime grow quickly.
	benchmarkWriteSizes = []int{1_000, 10_000, 100_000}
)

func benchmarkSizeLabel(n int) string {
	switch {
	case n%1_000_000 == 0:
		return fmt.Sprintf("%dM", n/1_000_000)
	case n%1_000 == 0:
		return fmt.Sprintf("%dK", n/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// benchmarkUniqueKeys returns n distinct keys that sort after every fixture key
// ("k..."), so insert benchmarks never update an existing record and always
// append at the end of the sorted array.
func benchmarkUniqueKeys(n int) [][]byte {
	keys := make([][]byte, n)
	for i := range keys {
		keys[i] = []byte(fmt.Sprintf("z%016d", i))
	}
	return keys
}

// preloadBenchmarkKVSSTable loads n records into a single SSTable and returns a
// store whose read path must go through the file. The SSTable is written with
// the production serializer rather than by appending n WAL entries (each of
// which fsyncs).
func preloadBenchmarkKVSSTable(b *testing.B, n int) (*KV, [][]byte, [][]byte) {
	b.Helper()

	store, keys, values := preloadBenchmarkKVInMemory(b, n)

	file := sstables.SortedFile{FileName: filepath.Join(b.TempDir(), "benchmark.sst")}
	if err := file.CreateFromSorted(&store.mem); err != nil {
		b.Fatalf("SortedFile.CreateFromSorted() returned error: %v", err)
	}

	store.mem.Clear()
	store.main = []sstables.SortedFile{file}

	b.Cleanup(func() {
		if err := store.main[0].Close(); err != nil {
			b.Errorf("SortedFile.Close() returned error: %v", err)
		}
	})

	return store, keys, values
}

func benchmarkGetExisting(b *testing.B, store *KV, keys, values [][]byte, order []int) {
	b.Helper()

	b.ReportAllocs()
	b.SetBytes(int64(benchmarkKeySize + benchmarkValueSize))
	b.ResetTimer()
	b.StartTimer()

	for i := 0; i < b.N; i++ {
		index := order[i%len(order)]

		value, ok, err := store.Get(keys[index])
		if err != nil {
			b.Fatalf("KV.Get() lookup %d returned error: %v", i, err)
		}
		if !ok {
			b.Fatalf("KV.Get() lookup %d returned ok=false for an existing key", i)
		}
		if !bytes.Equal(value, values[index]) {
			b.Fatalf("KV.Get() lookup %d returned the wrong value", i)
		}

		benchmarkSink ^= value[0]
	}
}

func benchmarkGetMissing(b *testing.B, store *KV, missing [][]byte, order []int) {
	b.Helper()

	b.ReportAllocs()
	b.ResetTimer()
	b.StartTimer()

	for i := 0; i < b.N; i++ {
		index := order[i%len(order)]

		_, ok, err := store.Get(missing[index])
		if err != ErrKeyNotFound {
			b.Fatalf("KV.Get() lookup %d returned error %v, want %v", i, err, ErrKeyNotFound)
		}
		if ok {
			b.Fatalf("KV.Get() lookup %d returned ok=true for a missing key", i)
		}

		benchmarkSink ^= missing[index][0]
	}
}

func benchmarkWriteNewKeys(b *testing.B, n int, mode UpdateMode) {
	b.Helper()

	b.ReportAllocs()
	b.StopTimer()

	b.Chdir(b.TempDir())
	store, _, _ := preloadBenchmarkKVWithWAL(b, n)

	newKeys := benchmarkUniqueKeys(b.N)
	values := generateBenchmarkValues(b.N, "ascending")
	b.SetBytes(int64(benchmarkWALHeaderSize + len(newKeys[0]) + len(values[0])))

	b.ResetTimer()
	b.StartTimer()
	for i := 0; i < b.N; i++ {
		updated, err := store.SetEx(newKeys[i], values[i], mode)
		if err != nil {
			b.Fatalf("KV.SetEx() write %d returned error: %v", i, err)
		}
		if updated {
			b.Fatalf("KV.SetEx() write %d reported an update for a unique key", i)
		}

		benchmarkSink ^= values[i][0]
	}
	b.StopTimer()

	closeBenchmarkKV(b, store)
}

func benchmarkWriteExistingKeys(b *testing.B, n int, mode UpdateMode) {
	b.Helper()

	b.ReportAllocs()
	b.StopTimer()

	b.Chdir(b.TempDir())
	store, keys, _ := preloadBenchmarkKVWithWAL(b, n)

	values := generateBenchmarkValues(n, "random")
	order := generateBenchmarkLookupOrder(n)
	b.SetBytes(int64(benchmarkWALHeaderSize + benchmarkKeySize + benchmarkValueSize))

	b.ResetTimer()
	b.StartTimer()
	for i := 0; i < b.N; i++ {
		index := order[i%len(order)]

		updated, err := store.SetEx(keys[index], values[index], mode)
		if err != nil {
			b.Fatalf("KV.SetEx() write %d returned error: %v", i, err)
		}
		if !updated {
			b.Fatalf("KV.SetEx() write %d reported a missing key", i)
		}

		benchmarkSink ^= values[index][0]
	}
	b.StopTimer()

	closeBenchmarkKV(b, store)
}

func benchmarkFullScan(b *testing.B, store *KV, start, stop []byte, desc bool, want int) {
	b.Helper()

	b.ReportAllocs()
	b.SetBytes(int64(want * (benchmarkKeySize + benchmarkValueSize)))
	b.ResetTimer()
	b.StartTimer()
	b.ReportMetric(float64(want), "records/op")

	for i := 0; i < b.N; i++ {
		iter, err := store.Range(start, stop, desc)
		if err != nil {
			b.Fatalf("KV.Range() scan %d returned error: %v", i, err)
		}

		scanned := 0
		for iter.Valid() {
			key := iter.Key()
			val := iter.Val()

			benchmarkSink ^= key[0]
			if len(val) > 0 {
				benchmarkSink ^= val[0]
			}

			scanned++
			if err := iter.Next(); err != nil {
				b.Fatalf("KV.Range() scan %d Next() returned error: %v", i, err)
			}
		}

		if scanned != want {
			b.Fatalf("KV.Range() scan %d visited %d records, want %d", i, scanned, want)
		}
	}
}

// BenchmarkRead measures point lookups (KV.Get) for existing and missing keys.
// Datasets are preloaded into the MemTable; up to benchmarkSSTableMaxSize
// records they are also measured through a single SSTable, which exercises the
// merged iterator and the on-disk binary search.
func BenchmarkRead(b *testing.B) {
	for _, n := range benchmarkReadSizes {
		b.Run(benchmarkSizeLabel(n), func(b *testing.B) {
			if n == 1_000_000 && testing.Short() {
				b.Skip("million-record benchmark skipped in short mode")
			}

			b.Run("memtable", func(b *testing.B) {
				store, keys, values := preloadBenchmarkKVInMemory(b, n)
				order := generateBenchmarkLookupOrder(n)
				missing := generateBenchmarkMissingKeys(n)

				b.Run("existing", func(b *testing.B) {
					benchmarkGetExisting(b, store, keys, values, order)
				})
				b.Run("missing", func(b *testing.B) {
					benchmarkGetMissing(b, store, missing, order)
				})
			})

			if n > benchmarkSSTableMaxSize {
				return
			}

			b.Run("sstable", func(b *testing.B) {
				store, keys, values := preloadBenchmarkKVSSTable(b, n)
				order := generateBenchmarkLookupOrder(n)
				missing := generateBenchmarkMissingKeys(n)

				b.Run("existing", func(b *testing.B) {
					benchmarkGetExisting(b, store, keys, values, order)
				})
				b.Run("missing", func(b *testing.B) {
					benchmarkGetMissing(b, store, missing, order)
				})
			})
		})
	}
}

// BenchmarkWrite measures the durable write path (existence check, WAL
// serialization, fsync, and sorted-array update) for inserts, updates, and both
// upsert cases. Every insert/upsert-new iteration uses a unique key.
func BenchmarkWrite(b *testing.B) {
	for _, n := range benchmarkWriteSizes {
		b.Run(benchmarkSizeLabel(n), func(b *testing.B) {
			b.Run("insert", func(b *testing.B) {
				benchmarkWriteNewKeys(b, n, ModeInsert)
			})
			b.Run("upsert-new", func(b *testing.B) {
				benchmarkWriteNewKeys(b, n, ModeUpsert)
			})
			b.Run("update", func(b *testing.B) {
				benchmarkWriteExistingKeys(b, n, ModeUpdate)
			})
			b.Run("upsert-existing", func(b *testing.B) {
				benchmarkWriteExistingKeys(b, n, ModeUpsert)
			})
		})
	}
}

// BenchmarkScan measures a full-table scan through KV.Range in both directions.
// Every record is visited and its key/value consumed so the scan cannot be
// optimized away; the record count is reported as records/op.
func BenchmarkScan(b *testing.B) {
	for _, n := range benchmarkScanSizes {
		b.Run(benchmarkSizeLabel(n), func(b *testing.B) {
			if n == 1_000_000 && testing.Short() {
				b.Skip("million-record benchmark skipped in short mode")
			}

			b.Run("memtable", func(b *testing.B) {
				store, keys, _ := preloadBenchmarkKVInMemory(b, n)

				b.Run("forward", func(b *testing.B) {
					benchmarkFullScan(b, store, keys[0], keys[n-1], false, n)
				})
				b.Run("reverse", func(b *testing.B) {
					benchmarkFullScan(b, store, keys[n-1], keys[0], true, n)
				})
			})

			if n > benchmarkSSTableMaxSize {
				return
			}

			b.Run("sstable", func(b *testing.B) {
				store, keys, _ := preloadBenchmarkKVSSTable(b, n)

				b.Run("forward", func(b *testing.B) {
					benchmarkFullScan(b, store, keys[0], keys[n-1], false, n)
				})
				b.Run("reverse", func(b *testing.B) {
					benchmarkFullScan(b, store, keys[n-1], keys[0], true, n)
				})
			})
		})
	}
}
