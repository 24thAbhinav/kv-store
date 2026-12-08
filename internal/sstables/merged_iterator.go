package sstables

import "bytes"

// levels[0] = MemTable iterator
// levels[1] = SSTable 1 iterator
// levels[2] = SSTable 2 iterator

// smallest keys gets priority this is for ranged scans for point scans lowest level gets prio
type MergedSortedKVIter struct {
	levels []SortedKVIter
	which  int
	dir    int
}

func (iter *MergedSortedKVIter) Deleted() bool {
	if !iter.Valid() {
		return false
	}
	return iter.levels[iter.which].Deleted()
}

func (iter *MergedSortedKVIter) Val() []byte {
	if !iter.Valid() {
		return nil
	}
	return iter.levels[iter.which].Val()
}
func (iter *MergedSortedKVIter) Key() []byte {
	if !iter.Valid() {
		return nil
	}
	return iter.levels[iter.which].Key()
}
func (iter *MergedSortedKVIter) Valid() bool {
	return iter.which >= 0
}

func (iter *MergedSortedKVIter) Next() error {
	if !iter.Valid() {
		if iter.dir != -1 {
			return nil
		}
		for _, level := range iter.levels {
			if err := level.Next(); err != nil {
				return err
			}
		}
		iter.dir = 1
		iter.which = levelsLowest(iter.levels)
		return nil
	}

	// If we were moving backward, reposition past the current key.
	if iter.dir == -1 {
		key := iter.Key()

		for _, level := range iter.levels {
			for level.Valid() && bytes.Compare(level.Key(), key) <= 0 {
				if err := level.Next(); err != nil {
					return err
				}
			}
		}
	} else {
		key := iter.Key()

		// Advance all iterators containing the current key.
		for _, level := range iter.levels {
			if level.Valid() && bytes.Equal(level.Key(), key) {
				if err := level.Next(); err != nil {
					return err
				}
			}
		}
	}

	iter.dir = 1
	iter.which = levelsLowest(iter.levels)

	return nil
}

func (iter *MergedSortedKVIter) Prev() error {
	if !iter.Valid() {
		if iter.dir != 1 {
			return nil
		}
		for _, level := range iter.levels {
			if err := level.Prev(); err != nil {
				return err
			}
		}
		iter.dir = -1
		iter.which = levelsHighest(iter.levels)
		return nil
	}

	// If we were moving forward, reposition before the current key.
	if iter.dir != -1 {
		key := iter.Key()

		for _, level := range iter.levels {
			for level.Valid() && bytes.Compare(level.Key(), key) >= 0 {
				if err := level.Prev(); err != nil {
					return err
				}
			}
		}
	} else {
		key := iter.Key()

		// Move all iterators containing the current key backward.
		for _, level := range iter.levels {
			if level.Valid() && bytes.Equal(level.Key(), key) {
				if err := level.Prev(); err != nil {
					return err
				}
			}
		}
	}

	iter.dir = -1
	iter.which = levelsHighest(iter.levels)

	return nil
}

func levelsLowest(levels []SortedKVIter) int {
	which := -1

	for i, level := range levels {
		if !level.Valid() {
			continue
		}

		if which == -1 || bytes.Compare(level.Key(), levels[which].Key()) < 0 {
			which = i
		}
	}

	return which
}

func levelsHighest(levels []SortedKVIter) int {
	which := -1

	for i, level := range levels {
		if !level.Valid() {
			continue
		}

		if which == -1 || bytes.Compare(level.Key(), levels[which].Key()) > 0 {
			which = i
		}
	}

	return which
}

// var memTable SortedKV
// var sstable SortedKV
//
//	merged := MergedSortedKV{
//	    memTable,
//	    sstable1,
//	    sstable2,
//	}
type MergedSortedKV []SortedKV

// levels:
// [MemTableIterator, SSTable1Iterator, SSTable2Iterator]
// these iterators and KV struct is there so we can iterate over both sstables and memtables altogether since both implement SortedKV interfacea
func (m MergedSortedKV) Iter() (iter SortedKVIter, err error) {
	levels := make([]SortedKVIter, len(m))
	for i, sub := range m {
		if levels[i], err = sub.Iter(); err != nil {
			return nil, err
		}
	}
	return &MergedSortedKVIter{levels: levels, which: levelsLowest(levels), dir: 0}, nil
}
func (m MergedSortedKV) Seek(key []byte) (iter SortedKVIter, err error) {
	levels := make([]SortedKVIter, len(m))

	for i, sub := range m {
		levels[i], err = sub.Seek(key)
		if err != nil {
			return nil, err
		}
	}

	return &MergedSortedKVIter{
		levels: levels,
		which:  levelsLowest(levels),
		dir:    0,
	}, nil
}

func (m MergedSortedKV) EstimatedSize() (total int) {
	for _, sub := range m {
		total += sub.EstimatedSize()
	}
	return total
}
