// Package logfile keeps the FMS log on disk, so problems can be looked into
// after the console window that showed them is gone.
package logfile

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Defaults keep about 50 MB of history: enough for a whole event.
const (
	DefaultMaxBytes = 10 << 20
	DefaultKeep     = 5
)

// Writer appends to a log file and starts a new one when it grows past
// MaxBytes, keeping the newest Keep old files as name.1 (newest) to name.Keep.
type Writer struct {
	path     string
	maxBytes int64
	keep     int

	mu   sync.Mutex
	file *os.File
	size int64
}

// Open opens path for appending, creating its directory.
func Open(path string, maxBytes int64, keep int) (*Writer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create log directory: %w", err)
	}
	writer := &Writer{path: path, maxBytes: maxBytes, keep: keep}
	if err := writer.open(); err != nil {
		return nil, err
	}
	return writer, nil
}

func (w *Writer) open() error {
	file, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open log file: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return err
	}
	w.file = file
	w.size = info.Size()
	return nil
}

// Write appends one log record. A record never splits across files.
func (w *Writer) Write(record []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return 0, os.ErrClosed
	}
	if w.size > 0 && w.size+int64(len(record)) > w.maxBytes {
		if err := w.rotate(); err != nil {
			return 0, err
		}
	}
	written, err := w.file.Write(record)
	w.size += int64(written)
	return written, err
}

// rotate shifts name.N to name.N+1, dropping the oldest, and starts a new file.
// Windows cannot rename an open file, so the current one is closed first.
func (w *Writer) rotate() error {
	if err := w.file.Close(); err != nil {
		return err
	}
	w.file = nil
	numbered := func(index int) string { return fmt.Sprintf("%s.%d", w.path, index) }
	_ = os.Remove(numbered(w.keep))
	for index := w.keep - 1; index >= 1; index-- {
		_ = os.Rename(numbered(index), numbered(index+1))
	}
	if w.keep > 0 {
		if err := os.Rename(w.path, numbered(1)); err != nil {
			return err
		}
	} else if err := os.Remove(w.path); err != nil {
		return err
	}
	return w.open()
}

// Close closes the current file.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}
