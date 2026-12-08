package sstables

type SortedFileIter struct {
	file    *SortedFile
	pos     int
	key     []byte
	val     []byte
	deleted bool
}

func (iter *SortedFileIter) Deleted() bool {
	return iter.deleted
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

	key, val, deleted, err := iter.file.index(iter.pos)
	if err != nil {
		return err
	}

	iter.key = key
	iter.val = val
	iter.deleted = deleted

	return nil
}

func (iter *SortedFileIter) Prev() error {
	iter.pos--

	if !iter.Valid() {
		iter.key = nil
		iter.val = nil
		iter.deleted = false
		return nil
	}

	key, val, deleted, err := iter.file.index(iter.pos)
	if err != nil {
		return err
	}

	iter.key = key
	iter.val = val
	iter.deleted = deleted

	return nil
}
