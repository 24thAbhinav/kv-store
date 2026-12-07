package sstables

type SortedKVIter interface {
	Valid() bool
	Key() []byte
	Val() []byte
	Deleted() bool
	Next() error
	Prev() error
}

type SortedKV interface {
	EstimatedSize() int

	Iter() (SortedKVIter, error)
	Seek(key []byte) (SortedKVIter, error)
}
