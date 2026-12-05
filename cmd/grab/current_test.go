// What this file does: Verifies the "grab current app" CLI command startup, loopback enforcement, and HTTP studio endpoints.
// What happens if deleted: The CLI integration tests for "grab current app" are removed.
package main

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCurrentAppCLI_LoopbackAndServe(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.grab.html"), []byte("<main><h1>{title}</h1></main>\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Reject non-loopback address
	var out, errBuf bytes.Buffer
	code := runContext(context.Background(), []string{"current", "app", "--dir", dir, "--addr", "0.0.0.0:8080", "--no-open"}, &out, &errBuf, nil)
	if code == 0 || !strings.Contains(errBuf.String(), "loopback") {
		t.Fatalf("expected non-loopback failure, code=%d stderr=%s", code, errBuf.String())
	}

	// Start studio on loopback ephemeral port and fetch / + /api/app/file-map
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan string, 1)
	done := make(chan int, 1)

	go func() {
		var sOut, sErr bytes.Buffer
		done <- runContext(ctx, []string{"current", "app", "--dir", dir, "--addr", "127.0.0.1:0", "--no-open"}, &sOut, &sErr, ready)
	}()

	var baseURL string
	select {
	case baseURL = <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for grab current app studio URL")
	}

	resp, err := http.Get(baseURL)
	if err != nil {
		t.Fatalf("GET %s failed: %v", baseURL, err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET / status=%d", resp.StatusCode)
	}

	mapResp, err := http.Get(strings.TrimSuffix(baseURL, "/") + "/api/app/file-map")
	if err != nil {
		t.Fatalf("GET /api/app/file-map failed: %v", err)
	}
	mapResp.Body.Close()
	if mapResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/app/file-map status=%d", mapResp.StatusCode)
	}

	cancel()
	select {
	case exitCode := <-done:
		if exitCode != 0 {
			t.Fatalf("expected exit code 0 on graceful shutdown, got %d", exitCode)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for studio shutdown")
	}
}
