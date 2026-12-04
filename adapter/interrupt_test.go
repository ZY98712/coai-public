package adapter

import (
	"errors"
	"testing"
)

func TestInterruptionIsNotRetried(t *testing.T) {
	for _, msg := range []string{"signal", "interrupted"} {
		err := errors.New(msg)
		if IsAvailableError(err) || !IsSkipError(err) {
			t.Fatalf("%q: a stopped answer must not be retried or sent to another channel", msg)
		}
	}
	upstream := errors.New("upstream overloaded")
	if !IsAvailableError(upstream) || IsSkipError(upstream) {
		t.Fatal("a real upstream error is still retried")
	}
	partial := &partialResponseError{upstream}
	if !IsPartialError(partial) || IsPartialError(upstream) {
		t.Fatal("partial answers are recognised")
	}
}
