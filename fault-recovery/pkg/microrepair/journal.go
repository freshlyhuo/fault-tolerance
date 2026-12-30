package microrepair

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

type journalRecord struct {
	Type        string   `json:"type,omitempty"`
	RequestID   string   `json:"request_id"`
	Fingerprint string   `json:"fingerprint"`
	Response    Response `json:"response"`
}

type startupLogRecord struct {
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Message   string    `json:"message"`
}

type journal struct {
	file    *os.File
	records map[string]journalRecord
	broken  bool
}

func openJournal(path string, maxRequests int) (*journal, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		return nil, fmt.Errorf("open repair journal: %w", err)
	}
	j := &journal{file: f, records: make(map[string]journalRecord)}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if info.Size() > 0 {
		var tail [1]byte
		if _, err := f.ReadAt(tail[:], info.Size()-1); err != nil || tail[0] != '\n' {
			f.Close()
			return nil, fmt.Errorf("incomplete repair journal tail; reconcile before restarting")
		}
	}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 4096), 2*1024*1024)
	for scanner.Scan() {
		var record journalRecord
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
			f.Close()
			return nil, fmt.Errorf("invalid repair journal record; reconcile before restarting")
		}
		if record.Type == "startup" {
			var entry startupLogRecord
			decoder := json.NewDecoder(bytes.NewReader(scanner.Bytes()))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&entry); err != nil || entry.Timestamp.IsZero() || strings.TrimSpace(entry.Message) == "" {
				f.Close()
				return nil, fmt.Errorf("invalid startup journal record; reconcile before restarting")
			}
			continue
		}
		if record.Type != "" || record.RequestID == "" || record.Fingerprint == "" {
			f.Close()
			return nil, fmt.Errorf("invalid repair journal record; reconcile before restarting")
		}
		j.records[record.RequestID] = record
		if len(j.records) > maxRequests {
			f.Close()
			return nil, fmt.Errorf("journal exceeds max_requests")
		}
	}
	if err := scanner.Err(); err != nil {
		f.Close()
		return nil, err
	}
	return j, nil
}

func (j *journal) save(id, fingerprint string, response Response) error {
	record := journalRecord{RequestID: id, Fingerprint: fingerprint, Response: response}
	if err := j.appendRecord(record); err != nil {
		return err
	}
	j.records[id] = record
	return nil
}

func (j *journal) appendRecord(record interface{}) error {
	if j.broken {
		return fmt.Errorf("journal is unavailable after a write failure")
	}
	b, err := json.Marshal(record)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	n, err := j.file.Write(b)
	if err == nil && n != len(b) {
		err = io.ErrShortWrite
	}
	if err == nil {
		err = j.file.Sync()
	}
	if err != nil {
		j.broken = true
		return err
	}
	return nil
}

// RecordStartupLog appends diagnostic JSON without consuming a request ID.
// Use the same mutex and durable writer as dispatch so records cannot interleave.
func (s *Service) RecordStartupLog(message string) error {
	if strings.TrimSpace(message) == "" {
		return fmt.Errorf("startup log message is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.journal.appendRecord(startupLogRecord{Type: "startup", Timestamp: time.Now().UTC(), Message: message})
}
