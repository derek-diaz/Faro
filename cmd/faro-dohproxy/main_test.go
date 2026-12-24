package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/derek/faro/internal/dohproxy"
)

func TestSavedRuntimeStartsWithoutDatabase(t *testing.T) {
	dir := t.TempDir()
	runtime := filepath.Join(dir, "faro-doh.json")
	want := dohproxy.RuntimeConfig{Generation: "accepted", Transport: "encrypted", UpstreamDNS: "1.1.1.1"}
	if err := dohproxy.WriteRuntimeConfig(runtime, want); err != nil {
		t.Fatal(err)
	}
	got, err := initialRuntimeConfig(context.Background(), filepath.Join(dir, "missing.db"), runtime)
	if err != nil || got != want {
		t.Fatalf("saved runtime = %+v, err = %v", got, err)
	}
}
