package fsbrowser

import (
	"testing"
	"time"
)

func closeBrowserAsync(browser *Browser) <-chan error {
	done := make(chan error, 1)
	go func() {
		done <- browser.Close()
	}()
	return done
}

func assertCloseStillWaiting(t *testing.T, done <-chan error, reason string) {
	t.Helper()
	select {
	case err := <-done:
		t.Fatalf("browser close returned before %s was released: %v", reason, err)
	case <-time.After(25 * time.Millisecond):
	}
}

func waitForBrowserClose(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("browser close failed: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for browser close")
	}
}
