package core

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"hash"
	"io"
	"os"
	"sort"
)

// Book.Write appends the workbook, then fills zero placeholders for the
// 512-byte CFB header and four-byte BOUNDSHEET offsets. Hash the bytes
// supplied by the encoder, even if someone edits the file before Sync.
// Only the backfills need to be kept in memory, independent of SST size.
type backfill struct {
	at   int64
	data []byte
}

type tempWriter struct {
	file      *os.File
	pos, size int64
	digest    hash.Hash
	fills     []backfill
}

func (w *tempWriter) Seek(offset int64, whence int) (int64, error) {
	pos, err := w.file.Seek(offset, whence)
	if err == nil {
		w.pos = pos
	}
	return pos, err
}

func (w *tempWriter) Write(p []byte) (int, error) {
	if w.pos == w.size {
		w.digest.Write(p)
		w.size += int64(len(p))
	} else {
		if w.pos+int64(len(p)) > w.size || len(p) > 512 {
			return 0, errTempChanged
		}
		w.fills = append(w.fills, backfill{w.pos, bytes.Clone(p)})
	}
	n, err := w.file.Write(p)
	w.pos += int64(n)
	return n, err
}

// Verify the final values of backfills byte for byte, hashing zeros in
// their place to reproduce the original stream. Never trust a digest
// obtained by reading the temporary path as the expected contents.
func (w *tempWriter) checkTempContent(f *os.File, original os.FileInfo) error {
	info, err := f.Stat()
	if err != nil || !os.SameFile(info, original) || info.Size() != w.size {
		return errTempChanged
	}
	sort.Slice(w.fills, func(i, j int) bool { return w.fills[i].at < w.fills[j].at })
	src := bufio.NewReaderSize(io.NewSectionReader(f, 0, w.size), 64<<10)
	h := sha256.New()
	var buf [512]byte
	var pos int64
	for _, fill := range w.fills {
		if fill.at < pos {
			return errTempChanged
		}
		if _, err := io.CopyN(h, src, fill.at-pos); err != nil {
			return errTempChanged
		}
		b := buf[:len(fill.data)]
		if _, err := io.ReadFull(src, b); err != nil || !bytes.Equal(b, fill.data) {
			return errTempChanged
		}
		clear(b)
		h.Write(b)
		pos = fill.at + int64(len(b))
	}
	n, err := io.Copy(h, src)
	if err != nil || n != w.size-pos || !bytes.Equal(h.Sum(nil), w.digest.Sum(nil)) {
		return errTempChanged
	}
	now, err := f.Stat()
	if err != nil || now.Size() != w.size || !info.ModTime().Equal(now.ModTime()) {
		return errTempChanged
	}
	return nil
}

func newTempWriter(f *os.File) *tempWriter {
	return &tempWriter{file: f, digest: sha256.New()}
}
