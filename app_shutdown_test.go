package main

import (
	"errors"
	"testing"
)

type shutdownCloser struct {
	err error
}

func (c shutdownCloser) Close() error { return c.err }

func TestCloseBrowserForShutdownReportsCleanupError(t *testing.T) {
	cleanupErr := errors.New("shutdown cleanup failed")
	var reported error
	closeBrowserForShutdown(shutdownCloser{err: cleanupErr}, func(err error) {
		reported = err
	})
	if !errors.Is(reported, cleanupErr) {
		t.Fatalf("reported error = %v", reported)
	}
}

func TestCloseBrowserForShutdownIgnoresSuccessfulClose(t *testing.T) {
	reported := false
	closeBrowserForShutdown(shutdownCloser{}, func(error) { reported = true })
	if reported {
		t.Fatal("successful close reported an error")
	}
}
