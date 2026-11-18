package microrepair

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

type journalRecord struct {
	RequestID   string   `json:"request_id"`
	Fingerprint string   `json:"fingerprint"`
	Response    Response `json:"response"`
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
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil || record.RequestID == "" || record.Fingerprint == "" {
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
	if j.broken {
		return fmt.Errorf("journal is unavailable after a write failure")
	}
	record := journalRecord{RequestID: id, Fingerprint: fingerprint, Response: response}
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
	j.records[id] = record
	return nil
}
