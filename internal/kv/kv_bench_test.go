package kv

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"testing"
)

const (
	benchmarkKeySize       = 16
	benchmarkValueSize     = 32
	benchmarkWALHeaderSize = 13 // checksum, key length, value length, deleted
)

var benchmarkSink byte

type benchmarkRangeCase struct {
	name  string
	start []byte
	stop  []byte
	count int
}

func openBenchmarkKV(b *testing.B) *KV {
	b.Helper()

	store := &KV{}
	if err := store.Open(); err != nil {
		b.Fatalf("KV.Open() returned error: %v", err)
	}
	return store
}

func closeBenchmarkKV(b *testing.B, store *KV) {
	b.Helper()

	if err := store.Close(); err != nil {
		b.Fatalf("KV.Close() returned error: %v", err)
	}
}

func resetBenchmarkKV(b *testing.B, store *KV) *KV {
	b.Helper()

	closeBenchmarkKV(b, store)
	if err := os.Remove("store.wal"); err != nil {
		b.Fatalf("remove store.wal: %v", err)
	}
	return openBenchmarkKV(b)
}

func benchmarkOrderIndexes(n int, order string) []int {
	indexes := make([]int, n)
	for i := range indexes {
		indexes[i] = i
	}

	if order == "ascending" {
		return indexes
	}
	if order == "descending" {
		for left, right := 0, len(indexes)-1; left < right; left, right = left+1, right-1 {
			indexes[left], indexes[right] = indexes[right], indexes[left]
		}
		return indexes
	}
	if order == "random" {
		rand.New(rand.NewSource(0x5eed+int64(n))).Shuffle(len(indexes), func(i, j int) {
			indexes[i], indexes[j] = indexes[j], indexes[i]
		})
		return indexes
	}

	panic(fmt.Sprintf("unknown benchmark order %q", order))
}

func generateBenchmarkKeys(n int, order string) [][]byte {
	orderedIndexes := benchmarkOrderIndexes(n, order)
	keys := make([][]byte, n)
	for position, index := range orderedIndexes {
		keys[position] = []byte(fmt.Sprintf("k%015d", index))
	}
	return keys
}

func generateBenchmarkValues(n int, order string) [][]byte {
	orderedIndexes := benchmarkOrderIndexes(n, order)
	values := make([][]byte, n)
	for position, index := range orderedIndexes {
		values[position] = []byte(fmt.Sprintf("v%031d", index))
	}
	return values
}

func generateBenchmarkLookupOrder(n int) []int {
	indexes := make([]int, n)
	for i := range indexes {
		indexes[i] = i
	}

	rand.New(rand.NewSource(0x10ad+int64(n))).Shuffle(len(indexes), func(i, j int) {
		indexes[i], indexes[j] = indexes[j], indexes[i]
	})
	return indexes
}

// preloadBenchmarkKVInMemory creates the state consumed by read benchmarks
// without opening the WAL or exercising the write path. Get and Range only
// depend on the sorted keys and aligned values.
func preloadBenchmarkKVInMemory(b *testing.B, n int) (*KV, [][]byte, [][]byte) {
	b.Helper()

	keys := generateBenchmarkKeys(n, "ascending")
	values := generateBenchmarkValues(n, "ascending")
	store := &KV{}
	for i := range keys {
		store.mem.Push(keys[i], values[i], false)
	}
	return store, keys, values
}

func preloadBenchmarkKVWithWAL(b *testing.B, n int) (*KV, [][]byte, [][]byte) {
	b.Helper()

	keys := generateBenchmarkKeys(n, "ascending")
	values := generateBenchmarkValues(n, "ascending")
	store := openBenchmarkKV(b)
	for i := range keys {
		store.mem.Push(keys[i], values[i], false)
	}
	return store, keys, values
}

func resetBenchmarkKVWithState(b *testing.B, store *KV, keys, values [][]byte) *KV {
	b.Helper()

	store = resetBenchmarkKV(b, store)
	for i := range keys {
		store.mem.Push(keys[i], values[i], false)
	}
	return store
}

func generateBenchmarkMissingKeys(n int) [][]byte {
	keys := make([][]byte, n)
	for i := range keys {
		// Existing fixtures use the "k" prefix, so "m" keys cannot exist.
		keys[i] = []byte(fmt.Sprintf("m%015d", i))
	}
	return keys
}

func benchmarkRangeCases(keys [][]byte) []benchmarkRangeCase {
	counts := []int{1, 100}
	if len(keys) >= 1000 {
		counts = append(counts, 1000)
	}

	cases := make([]benchmarkRangeCase, 0, len(counts)+1)
	for _, count := range counts {
		startIndex := (len(keys) - count) / 2
		cases = append(cases, benchmarkRangeCase{
			name:  fmt.Sprintf("%d", count),
			start: keys[startIndex],
			stop:  keys[startIndex+count-1],
			count: count,
		})
	}
	cases = append(cases, benchmarkRangeCase{
		name:  "full",
		start: keys[0],
		stop:  keys[len(keys)-1],
		count: len(keys),
	})
	return cases
}

func BenchmarkKVSetNew(b *testing.B) {
	for _, n := range []int{1_000, 10_000, 100_000} {
		n := n
		b.Run(fmt.Sprintf("%dK", n/1_000), func(b *testing.B) {
			for _, order := range []string{"ascending", "descending", "random"} {
				order := order
				b.Run(order, func(b *testing.B) {
					b.ReportAllocs()
					b.SetBytes(int64(n * (benchmarkWALHeaderSize + benchmarkKeySize + benchmarkValueSize)))
					b.StopTimer()

					b.Chdir(b.TempDir())
					keys := generateBenchmarkKeys(n, order)
					values := generateBenchmarkValues(n, order)
					store := openBenchmarkKV(b)

					b.ResetTimer()
					b.StartTimer()
					for batch := 0; batch < b.N; batch++ {
						if batch > 0 {
							b.StopTimer()
							store = resetBenchmarkKV(b, store)
							b.StartTimer()
						}

						for i := range keys {
							updated, err := store.Set(keys[i], values[i])
							if err != nil {
								b.Fatalf("KV.Set() batch=%d record=%d returned error: %v", batch, i, err)
							}
							if updated {
								b.Fatalf("KV.Set() batch=%d record=%d reported an update for a new key", batch, i)
							}
						}
					}
					b.StopTimer()
					closeBenchmarkKV(b, store)
				})
			}
		})
	}
}

func BenchmarkKVGetExisting(b *testing.B) {
	for _, n := range []int{1_000, 10_000, 100_000, 500_000} {
		n := n
		b.Run(fmt.Sprintf("%dK", n/1_000), func(b *testing.B) {
			b.ReportAllocs()
			b.StopTimer()

			store, keys, values := preloadBenchmarkKVInMemory(b, n)
			lookupOrder := generateBenchmarkLookupOrder(n)

			b.ResetTimer()
			b.StartTimer()
			for i := 0; i < b.N; i++ {
				index := lookupOrder[i%len(lookupOrder)]
				value, ok, err := store.Get(keys[index])
				if err != nil {
					b.Fatalf("KV.Get() lookup=%d returned error: %v", i, err)
				}
				if !ok {
					b.Fatalf("KV.Get() lookup=%d returned ok=false", i)
				}
				if !bytes.Equal(value, values[index]) {
					b.Fatalf("KV.Get() lookup=%d returned value %q, want %q", i, value, values[index])
				}
				benchmarkSink ^= value[0]
			}
			b.StopTimer()
		})
	}
}

func BenchmarkKVGetMissing(b *testing.B) {
	for _, n := range []int{1_000, 10_000, 100_000, 500_000} {
		n := n
		b.Run(fmt.Sprintf("%dK", n/1_000), func(b *testing.B) {
			b.ReportAllocs()
			b.StopTimer()

			store, _, _ := preloadBenchmarkKVInMemory(b, n)
			missingKeys := generateBenchmarkMissingKeys(n)
			lookupOrder := generateBenchmarkLookupOrder(n)

			b.ResetTimer()
			b.StartTimer()
			for i := 0; i < b.N; i++ {
				index := lookupOrder[i%len(lookupOrder)]
				_, ok, err := store.Get(missingKeys[index])
				if err != ErrKeyNotFound {
					b.Fatalf("KV.Get() lookup=%d returned error %v, want %v", i, err, ErrKeyNotFound)
				}
				if ok {
					b.Fatalf("KV.Get() lookup=%d returned ok=true for missing key", i)
				}
				benchmarkSink ^= missingKeys[index][0]
			}
			b.StopTimer()
		})
	}
}

func BenchmarkKVRange(b *testing.B) {
	for _, n := range []int{1_000, 10_000, 100_000} {
		n := n
		b.Run(fmt.Sprintf("%dK", n/1_000), func(b *testing.B) {
			b.StopTimer()
			store, keys, _ := preloadBenchmarkKVInMemory(b, n)
			cases := benchmarkRangeCases(keys)

			for _, benchmarkCase := range cases {
				benchmarkCase := benchmarkCase
				b.Run(benchmarkCase.name, func(b *testing.B) {
					b.ReportAllocs()
					b.SetBytes(int64(benchmarkCase.count * (benchmarkKeySize + benchmarkValueSize)))
					b.ResetTimer()

					for i := 0; i < b.N; i++ {
						iter, err := store.Range(benchmarkCase.start, benchmarkCase.stop, false)
						if err != nil {
							b.Fatalf("KV.Range() iteration=%d returned error: %v", i, err)
						}

						count := 0
						for iter.Valid() {
							key := iter.Key()
							value := iter.Val()
							if len(key) != benchmarkKeySize || len(value) != benchmarkValueSize {
								b.Fatalf("KV.Range() iteration=%d returned key/value sizes %d/%d, want %d/%d", i, len(key), len(value), benchmarkKeySize, benchmarkValueSize)
							}
							benchmarkSink ^= key[0] ^ value[0]
							count++
							if err := iter.Next(); err != nil {
								b.Fatalf("KV.Range() iteration=%d Next() returned error: %v", i, err)
							}
						}

						if count != benchmarkCase.count {
							b.Fatalf("KV.Range() iteration=%d scanned %d records, want %d", i, count, benchmarkCase.count)
						}
					}
				})
			}

			b.StopTimer()
		})
	}
}

// Each benchmark operation updates one existing key. The key set remains
// fixed, while the WAL grows by one durable update per operation.
func BenchmarkKVUpdateExisting(b *testing.B) {
	for _, n := range []int{1_000, 10_000, 100_000} {
		n := n
		b.Run(fmt.Sprintf("%dK", n/1_000), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(benchmarkWALHeaderSize + benchmarkKeySize + benchmarkValueSize))
			b.StopTimer()

			b.Chdir(b.TempDir())
			store, keys, _ := preloadBenchmarkKVWithWAL(b, n)
			updateValues := generateBenchmarkValues(n, "random")
			lookupOrder := generateBenchmarkLookupOrder(n)

			b.ResetTimer()
			b.StartTimer()
			for i := 0; i < b.N; i++ {
				index := lookupOrder[i%len(lookupOrder)]
				updated, err := store.SetEx(keys[index], updateValues[index], ModeUpdate)
				if err != nil {
					b.Fatalf("KV.SetEx() update=%d returned error: %v", i, err)
				}
				if !updated {
					b.Fatalf("KV.SetEx() update=%d reported a missing key", i)
				}
				benchmarkSink ^= updateValues[index][0]
			}
			b.StopTimer()
			closeBenchmarkKV(b, store)
		})
	}
}

// Each benchmark operation deletes the complete dataset once. The WAL reset
// and direct state rebuild happen outside the timed section for each batch.
func BenchmarkKVDeleteExisting(b *testing.B) {
	for _, n := range []int{1_000, 10_000, 100_000} {
		n := n
		b.Run(fmt.Sprintf("%dK", n/1_000), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(n * (benchmarkWALHeaderSize + benchmarkKeySize)))
			b.StopTimer()

			b.Chdir(b.TempDir())
			store, keys, values := preloadBenchmarkKVWithWAL(b, n)
			deleteOrder := generateBenchmarkLookupOrder(n)

			b.ResetTimer()
			b.StartTimer()
			for batch := 0; batch < b.N; batch++ {
				if batch > 0 {
					b.StopTimer()
					store = resetBenchmarkKVWithState(b, store, keys, values)
					b.StartTimer()
				}

				for i, index := range deleteOrder {
					deleted, err := store.Del(keys[index])
					if err != nil {
						b.Fatalf("KV.Del() batch=%d deletion=%d returned error: %v", batch, i, err)
					}
					if !deleted {
						b.Fatalf("KV.Del() batch=%d deletion=%d targeted a missing key", batch, i)
					}
					benchmarkSink ^= keys[index][0]
				}
			}
			b.StopTimer()
			closeBenchmarkKV(b, store)
		})
	}
}
