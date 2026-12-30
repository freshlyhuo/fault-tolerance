package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const maxLogBytes = 256 * 1024

// diagnosticLog writes independently to the console and a bounded file. Go's
// log.Logger serializes calls. A broken console must not hide the file log,
// and a full filesystem must not stop the resource loop.
type diagnosticLog struct {
	path     string
	limit    int64
	size     int64
	file     *os.File
	console  io.Writer
	disabled bool
}

func newDiagnosticLog(path string, limit int64, console io.Writer) (*diagnosticLog, error) {
	w := &diagnosticLog{path: path, limit: limit, console: console}
	if path == "" {
		return w, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, err
	}
	if err := w.open(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *diagnosticLog) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	w.file, w.size = f, info.Size()
	return nil
}

func (w *diagnosticLog) rotate() error {
	if err := w.file.Close(); err != nil {
		return err
	}
	w.file = nil
	// Remove an existing backup explicitly for SylixOS rename compatibility.
	if err := os.Remove(w.path + ".1"); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(w.path, w.path+".1"); err != nil {
		return err
	}
	return w.open()
}

func (w *diagnosticLog) Write(p []byte) (int, error) {
	if w.console != nil {
		_, _ = w.console.Write(p)
	}
	if w.file == nil || w.disabled {
		return len(p), nil
	}
	// Cap even a single unexpectedly large diagnostic message.
	data := p
	if int64(len(data)) > w.limit {
		data = data[int64(len(data))-w.limit:]
	}
	var err error
	if w.size+int64(len(data)) > w.limit {
		err = w.rotate()
	}
	if err == nil {
		var n int
		n, err = w.file.Write(data)
		w.size += int64(n)
		if err == nil && n != len(data) {
			err = io.ErrShortWrite
		}
	}
	if err != nil {
		w.disabled = true
		if w.file != nil {
			_ = w.file.Close()
			w.file = nil
		}
		if w.console != nil {
			fmt.Fprintf(w.console, "[data_center] stage=log_disabled path=%q error=%q; continuing with console logs\n", w.path, err)
		}
	}
	return len(p), nil
}

func (w *diagnosticLog) Close() error {
	if w.file != nil {
		err := w.file.Close()
		w.file = nil
		return err
	}
	return nil
}
