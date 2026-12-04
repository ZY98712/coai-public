package utils

import (
	"errors"
	"io"
	"strings"
	"testing"
)

type failedReader struct{}

func (failedReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
func TestLegacyScannerPreservesErrors(t *testing.T) {
	want := errors.New("interrupted")
	err := processLegacySSE(io.NopCloser(strings.NewReader("data: {}\n")), func(string) error { return want })
	if err == nil || !errors.Is(err.Error, want) {
		t.Fatal("callback error swallowed")
	}
	err = processLegacySSE(io.NopCloser(failedReader{}), func(string) error { return nil })
	if err == nil || !errors.Is(err.Error, io.ErrUnexpectedEOF) {
		t.Fatal("read error swallowed")
	}
}

func TestFullScannerPreservesErrors(t *testing.T) {
	want := errors.New("interrupted")
	err := processFullSSE(io.NopCloser(strings.NewReader("event: delta\ndata: {}\n\n")), func(string) error { return want })
	if err == nil || !errors.Is(err.Error, want) {
		t.Fatal("callback error swallowed")
	}
	err = processFullSSE(io.NopCloser(failedReader{}), func(string) error { return nil })
	if err == nil || !errors.Is(err.Error, io.ErrUnexpectedEOF) {
		t.Fatal("read error swallowed")
	}
}
