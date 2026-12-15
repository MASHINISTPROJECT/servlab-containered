package podman

import (
	"archive/tar"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestCleanContainerPath(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"", "/"},
		{"etc/../var/log", "/var/log"},
		{"/home/user", "/home/user"},
	}
	for _, test := range tests {
		got, err := cleanContainerPath(test.input)
		if err != nil {
			t.Fatalf("cleanContainerPath(%q): %v", test.input, err)
		}
		if got != test.want {
			t.Errorf("cleanContainerPath(%q) = %q, want %q", test.input, got, test.want)
		}
	}
	if _, err := cleanContainerPath("/tmp/\x00bad"); err == nil {
		t.Error("expected null byte path to fail")
	}
}

func TestArchiveEntryName(t *testing.T) {
	tests := []struct {
		archive string
		base    string
		name    string
		nested  bool
	}{
		{"./passwd", "/etc", "passwd", false},
		{"etc/passwd", "/etc", "passwd", false},
		{"usr/bin/tool", "/", "usr", true},
		{".", "/", "", false},
	}
	for _, test := range tests {
		name, nested := archiveEntryName(test.archive, test.base)
		if name != test.name || nested != test.nested {
			t.Errorf("archiveEntryName(%q, %q) = (%q, %v), want (%q, %v)", test.archive, test.base, name, nested, test.name, test.nested)
		}
	}
}

func TestBoundedBuffer(t *testing.T) {
	buffer := &boundedBuffer{max: 5}
	written, err := buffer.Write([]byte("abcdefgh"))
	if err != nil || written != 8 {
		t.Fatalf("Write() = (%d, %v), want full input consumed", written, err)
	}
	if got := buffer.String(); got != "abcde" {
		t.Errorf("String() = %q, want %q", got, "abcde")
	}
	if !buffer.Truncated() {
		t.Error("expected output to be marked truncated")
	}
	if !strings.HasPrefix(buffer.String(), "abc") {
		t.Error("buffer did not retain the output prefix")
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}

func TestParseContainerArchiveEntriesStreamsLargeFiles(t *testing.T) {
	archiveReader, archiveWriter := io.Pipe()
	writerDone := make(chan error, 1)
	go func() {
		tarWriter := tar.NewWriter(archiveWriter)
		err := tarWriter.WriteHeader(&tar.Header{Name: "./large.bin", Mode: 0o644, Size: maxFileArchiveBytes + 1, Typeflag: tar.TypeReg})
		if err == nil {
			_, err = io.CopyN(tarWriter, zeroReader{}, maxFileArchiveBytes+1)
		}
		if err == nil {
			err = tarWriter.WriteHeader(&tar.Header{Name: "./visible.txt", Mode: 0o600, Size: 0, Typeflag: tar.TypeReg})
		}
		if closeErr := tarWriter.Close(); err == nil {
			err = closeErr
		}
		writerDone <- errors.Join(err, archiveWriter.CloseWithError(err))
	}()

	entries, parseErr := parseContainerArchiveEntries(tar.NewReader(archiveReader), "/")
	_ = archiveReader.Close()
	writeErr := <-writerDone
	if parseErr != nil {
		t.Fatalf("parse large archive: %v", parseErr)
	}
	if writeErr != nil {
		t.Fatalf("write large archive: %v", writeErr)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}
}
