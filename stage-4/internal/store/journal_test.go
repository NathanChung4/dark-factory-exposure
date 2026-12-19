package store

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The files stage4-first-journal* were made by the first build of stage 4, which
// wrote a plan's upgrades both in the change and in the reply: its journal after
// some requests, the export it then gave and the response to the first plan.
func firstJournal(t *testing.T) (dir string, export []byte, firstPlan string) {
	t.Helper()
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "journal.log"), read("stage4-first-journal.log"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, read("stage4-first-journal-export.json"), string(read("stage4-first-journal-plan.json"))
}

func exportOf(t *testing.T, dir string) []byte {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	export, err := s.Export()
	if err != nil {
		t.Fatal(err)
	}
	return export
}

// entries reads the records of a journal file.
func entries(t *testing.T, dir string) []record {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "journal.log"))
	if err != nil {
		t.Fatal(err)
	}
	var out []record
	for len(data) > 0 {
		end := 8 + int(binary.LittleEndian.Uint32(data))
		var entry record
		if err := json.Unmarshal(data[8:end], &entry); err != nil {
			t.Fatal(err)
		}
		out, data = append(out, entry), data[end:]
	}
	return out
}

func TestOpensTheFirstJournal(t *testing.T) {
	dir, export, firstPlan := firstJournal(t)
	if got := exportOf(t, dir); !bytes.Equal(got, export) {
		t.Fatalf("export after replay:\n%s\nwant:\n%s", got, export)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Write(func(tx *Tx) {
		reply, ok := tx.Reply(Caller{Role: Ops}, "plan-3")
		if !ok || reply.Response != firstPlan {
			t.Errorf("reply %v %q, want %q", ok, reply.Response, firstPlan)
		}
	})
}

// The same requests journaled today, with the upgrades of each plan only in its
// reply, replay to the same state.
func TestPlanUpgradesAreJournaledOnce(t *testing.T) {
	old, export, _ := firstJournal(t)
	exportOf(t, old) // the file is one a store can open
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	planned := 0
	for _, entry := range entries(t, old) {
		if entry.Reset != nil {
			if err := s.Reset(*entry.Reset); err != nil {
				t.Fatal(err)
			}
			continue
		}
		var reply Reply
		if err := json.Unmarshal(entry.Reply, &reply); err != nil {
			t.Fatal(err)
		}
		s.Write(func(tx *Tx) {
			if entry.Change != nil {
				tx.Apply(*entry.Change)
			}
			tx.Remember(reply)
		})
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries(t, dir) {
		if c := entry.Change; c != nil && c.Planned {
			planned++
			if c.Upgrades != nil {
				t.Errorf("day %d: the change lists %d upgrades", c.Day, len(c.Upgrades))
			}
		}
	}
	if planned != 4 {
		t.Fatalf("%d plans journaled", planned)
	}
	if got := exportOf(t, dir); !bytes.Equal(got, export) {
		t.Fatalf("export after replay:\n%s\nwant:\n%s", got, export)
	}
}
