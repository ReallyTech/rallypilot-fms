package logfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotatesAndKeepsNewestFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "rallypilot.log")
	writer, err := Open(path, 20, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range []string{"first record 1\n", "second record\n", "third record\n", "fourth record\n"} {
		if _, err := writer.Write([]byte(record)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	// Each record overflows 20 bytes together with the one before, so every file holds one.
	if got := read(path); got != "fourth record\n" {
		t.Errorf("current file: %q", got)
	}
	if got := read(path + ".1"); got != "third record\n" {
		t.Errorf("newest old file: %q", got)
	}
	if got := read(path + ".2"); got != "second record\n" {
		t.Errorf("oldest kept file: %q", got)
	}
	if _, err := os.Stat(path + ".3"); !os.IsNotExist(err) {
		t.Errorf("more files kept than asked: %v", err)
	}
}

func TestAppendsAcrossRestarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rallypilot.log")
	for _, record := range []string{"before restart\n", "after restart\n"} {
		writer, err := Open(path, DefaultMaxBytes, DefaultKeep)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(record)); err != nil {
			t.Fatal(err)
		}
		writer.Close()
	}
	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), "before restart\n") || !strings.HasSuffix(string(data), "after restart\n") {
		t.Errorf("log after restart: %q", data)
	}
	writer, _ := Open(path, DefaultMaxBytes, DefaultKeep)
	writer.Close()
	if _, err := writer.Write([]byte("late")); err == nil {
		t.Error("write after close accepted")
	}
}
