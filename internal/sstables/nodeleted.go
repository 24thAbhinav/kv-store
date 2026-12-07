package sstables

type NoDeletedIter struct {
	SortedKVIter
}

func (iter NoDeletedIter) Next() error {
	if err := iter.SortedKVIter.Next(); err != nil {
		return err
	}

	for iter.Valid() && iter.Deleted() {
		if err := iter.SortedKVIter.Next(); err != nil {
			return err
		}
	}

	return nil
}

func (iter NoDeletedIter) Prev() error {
	if err := iter.SortedKVIter.Prev(); err != nil {
		return err
	}

	for iter.Valid() && iter.Deleted() {
		if err := iter.SortedKVIter.Prev(); err != nil {
			return err
		}
	}

	return nil
}

func FilterDeleted(iter SortedKVIter) (SortedKVIter, error) {
	wrapped := NoDeletedIter{
		SortedKVIter: iter,
	}

	for wrapped.Valid() && wrapped.Deleted() {
		if err := wrapped.Next(); err != nil {
			return nil, err
		}
	}

	return wrapped, nil
}
