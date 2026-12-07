package sstables

import (
	"encoding/binary"
	"os"
)

type SortedFile struct {
	FileName string
	fp       *os.File
	nkeys    int
}

func (file *SortedFile) EstimatedSize() int { return file.nkeys }

func (file *SortedFile) Iter() (SortedKVIter, error) {
	return file.Seek(nil)
}

func (file *SortedFile) Open() error {
	fp, err := os.Open(file.FileName)
	if err != nil {
		return err
	}

	var count [8]byte
	if _, err := fp.ReadAt(count[:], 0); err != nil {
		_ = fp.Close()
		return err
	}

	file.fp = fp
	file.nkeys = int(binary.LittleEndian.Uint64(count[:]))
	return nil
}
func (file *SortedFile) Close() error {
	if file.fp == nil {
		return nil
	}

	err := file.fp.Close()
	file.fp = nil
	return err
}
