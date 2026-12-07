package sstables

type SortedFileIter struct {
	file *SortedFile
	pos  int
	key  []byte
	val  []byte
}

func (iter *SortedFileIter) Deleted() bool {
	return false
}
func (iter *SortedFileIter) Valid() bool {
	return 0 <= iter.pos && iter.pos < iter.file.nkeys
}
func (iter *SortedFileIter) Key() []byte { return iter.key }
func (iter *SortedFileIter) Val() []byte { return iter.val }

func (iter *SortedFileIter) Next() error {
	iter.pos++

	if !iter.Valid() {
		iter.key = nil
		iter.val = nil
		return nil
	}

	key, val, err := iter.file.index(iter.pos)
	if err != nil {
		return err
	}

	iter.key = key
	iter.val = val

	return nil
}

func (iter *SortedFileIter) Prev() error {
	iter.pos--

	if !iter.Valid() {
		iter.key = nil
		iter.val = nil
		return nil
	}

	key, val, err := iter.file.index(iter.pos)
	if err != nil {
		return err
	}

	iter.key = key
	iter.val = val

	return nil
}
