package sstables

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"os"
)

type KVMetaStore struct {
	Slots [2]KVMetaItem
}

type KVMetaItem struct {
	FileName string
	fp       *os.File
	data     KVMetaData
}

type KVMetaData struct {
	Version  uint64
	SSTables []string
}

func (meta *KVMetaStore) Open() error {
	for i := range meta.Slots {
		name := meta.Slots[i].FileName

		fp, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE, 0644)
		if err != nil {
			_ = meta.Close()
			return err
		}

		meta.Slots[i].fp = fp

		data, err := readMeta(fp)
		if err != nil {

			continue
		}

		meta.Slots[i].data = data
	}

	return nil
}

func (meta *KVMetaStore) Close() error {
	var firstErr error

	for i := range meta.Slots {
		if meta.Slots[i].fp != nil {
			if err := meta.Slots[i].fp.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
			meta.Slots[i].fp = nil
		}
	}

	return firstErr
}

func (meta *KVMetaStore) Get() KVMetaData {
	if meta.Slots[0].data.Version >= meta.Slots[1].data.Version {
		return meta.Slots[0].data
	}

	return meta.Slots[1].data
}

func (meta *KVMetaStore) Set(data KVMetaData) error {
	// Find the latest version.
	current := meta.Get()

	// Keep the version monotonic. Callers may pass the version already used
	// for the SSTable filename so metadata and filenames stay in sync.
	if data.Version <= current.Version {
		data.Version = current.Version + 1
	}

	// Find the slot with the smaller version.
	idx := 0
	if meta.Slots[0].data.Version > meta.Slots[1].data.Version {
		idx = 1
	}

	item := &meta.Slots[idx]

	if item.fp == nil {
		return errors.New("metadata file is not open")
	}

	// Serialize metadata.
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}

	// Calculate checksum of serialized data.
	checksum := crc32.ChecksumIEEE(payload)

	// File format: [4-byte checksum][JSON payload]
	record := make([]byte, 4+len(payload))
	binary.LittleEndian.PutUint32(record[:4], checksum)
	copy(record[4:], payload)

	// Overwrite the older metadata copy.
	if err := item.fp.Truncate(0); err != nil {
		return err
	}

	if _, err := item.fp.Seek(0, 0); err != nil {
		return err
	}

	if _, err := item.fp.Write(record); err != nil {
		return err
	}

	// Persist changes to disk.
	if err := item.fp.Sync(); err != nil {
		return err
	}

	// Update in-memory metadata only after successful persistence.
	item.data = data

	return nil
}

func readMeta(fp *os.File) (KVMetaData, error) {
	var data KVMetaData

	record, err := os.ReadFile(fp.Name())
	if err != nil {
		return data, err
	}

	// At least 4 bytes for checksum and 1 byte for payload.
	if len(record) < 5 {
		return data, errors.New("invalid metadata file")
	}

	expected := binary.LittleEndian.Uint32(record[:4])
	payload := record[4:]

	actual := crc32.ChecksumIEEE(payload)
	if expected != actual {
		return data, errors.New("metadata checksum mismatch")
	}

	if err := json.Unmarshal(payload, &data); err != nil {
		return data, err
	}

	return data, nil
}
