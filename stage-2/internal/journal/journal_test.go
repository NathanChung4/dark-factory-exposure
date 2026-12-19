package journal

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func open(t *testing.T, dir string) (*Journal, []string) {
	t.Helper()
	j, records, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	var got []string
	for _, r := range records {
		got = append(got, string(r))
	}
	return j, got
}

func appendAll(t *testing.T, j *Journal, records ...string) {
	t.Helper()
	for _, r := range records {
		if err := j.Append([]byte(r)); err != nil {
			t.Fatalf("Append: %v", err)
		}
	}
}

func TestRecordsComeBackInOrder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "data")
	j, got := open(t, dir)
	if len(got) != 0 {
		t.Fatalf("new journal holds %q", got)
	}
	want := []string{"one", "", "three", strings.Repeat("x", 1<<20)}
	appendAll(t, j, want...)
	if err := j.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := j.Append([]byte("late")); err == nil {
		t.Error("Append after Close succeeded")
	}
	if _, got = open(t, dir); !slices.Equal(got, want) {
		t.Errorf("got %d records, want %d", len(got), len(want))
	}
}

func TestTornTailAtEveryByte(t *testing.T) {
	dir := t.TempDir()
	j, _ := open(t, dir)
	appendAll(t, j, "first", "second")
	path := filepath.Join(dir, fileName)
	whole, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	appendAll(t, j, "third record")
	full, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for cut := len(whole); cut < len(full); cut++ {
		torn := t.TempDir()
		if err := os.WriteFile(filepath.Join(torn, fileName), full[:cut], 0o600); err != nil {
			t.Fatal(err)
		}
		j, got := open(t, torn)
		if !slices.Equal(got, []string{"first", "second"}) {
			t.Fatalf("cut at %d: got %q", cut, got)
		}
		appendAll(t, j, "after")
		j.Close()
		if _, got := open(t, torn); !slices.Equal(got, []string{"first", "second", "after"}) {
			t.Fatalf("cut at %d, after append: got %q", cut, got)
		}
	}
}

func TestGarbageTailIsDropped(t *testing.T) {
	for name, tail := range map[string][]byte{
		"zeros":     make([]byte, 64),
		"noise":     bytes.Repeat([]byte{0xff}, 64),
		"bad bytes": {3, 0, 0, 0, 1, 2, 3, 4, 'a', 'b', 'c'},
	} {
		dir := t.TempDir()
		j, _ := open(t, dir)
		appendAll(t, j, "kept")
		j.Close()
		f, err := os.OpenFile(filepath.Join(dir, fileName), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		f.Write(tail)
		f.Close()
		j, got := open(t, dir)
		appendAll(t, j, "next")
		j.Close()
		if _, again := open(t, dir); !slices.Equal(got, []string{"kept"}) || !slices.Equal(again, []string{"kept", "next"}) {
			t.Errorf("%s: got %q then %q", name, got, again)
		}
	}
}

func TestReplace(t *testing.T) {
	dir := t.TempDir()
	j, _ := open(t, dir)
	appendAll(t, j, "old1", "old2")
	if err := j.Replace([][]byte{[]byte("new1"), []byte("new2")}); err != nil {
		t.Fatalf("Replace: %v", err)
	}
	appendAll(t, j, "new3")
	j.Close()
	j, got := open(t, dir)
	if !slices.Equal(got, []string{"new1", "new2", "new3"}) {
		t.Fatalf("got %q", got)
	}
	if err := j.Replace(nil); err != nil {
		t.Fatalf("Replace(nil): %v", err)
	}
	j.Close()
	if _, got := open(t, dir); len(got) != 0 {
		t.Fatalf("got %q after replacing with nothing", got)
	}
}

func TestInterruptedReplaceKeepsOldRecords(t *testing.T) {
	dir := t.TempDir()
	j, _ := open(t, dir)
	appendAll(t, j, "old")
	j.Close()
	if err := os.WriteFile(filepath.Join(dir, tempName), []byte("half a replacement"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, got := open(t, dir); !slices.Equal(got, []string{"old"}) {
		t.Fatalf("got %q", got)
	}
}

func TestConcurrentAppendsAreAllKept(t *testing.T) {
	dir := t.TempDir()
	j, _ := open(t, dir)
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			for n := range 20 {
				if err := j.Append(fmt.Appendf(nil, "%d-%d", i, n)); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	j.Close()
	if _, got := open(t, dir); len(got) != 1000 {
		t.Fatalf("got %d records", len(got))
	}
}

// TestSurvivesKill kills a writing process with SIGKILL and checks that every
// record it reported as appended is still there.
func TestSurvivesKill(t *testing.T) {
	if dir := os.Getenv("JOURNAL_KILL_DIR"); dir != "" {
		j, records, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		for n := len(records); ; n++ {
			if err := j.Append([]byte(strconv.Itoa(n))); err != nil {
				t.Fatal(err)
			}
			fmt.Printf("ack %d\n", n)
		}
	}
	dir := t.TempDir()
	acked := -1
	for round := range 5 {
		cmd := exec.Command(os.Args[0], "-test.run=^TestSurvivesKill$")
		cmd.Env = append(os.Environ(), "JOURNAL_KILL_DIR="+dir)
		var out bytes.Buffer
		cmd.Stdout = &out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(50+20*round) * time.Millisecond)
		cmd.Process.Kill()
		cmd.Wait()
		lines := strings.Split(out.String(), "\n")
		for _, line := range lines[:len(lines)-1] { // the last may be cut short
			if n, ok := strings.CutPrefix(line, "ack "); ok {
				acked, _ = strconv.Atoi(n)
			}
		}
		j, got := open(t, dir)
		j.Close()
		if len(got) <= acked {
			t.Fatalf("round %d: %d records, but %d was acknowledged", round, len(got), acked)
		}
		for i, r := range got {
			if r != strconv.Itoa(i) {
				t.Fatalf("round %d: record %d is %q", round, i, r)
			}
		}
	}
	if acked < 0 {
		t.Fatal("the writer never appended")
	}
}
