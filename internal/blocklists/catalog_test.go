package blocklists

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
)

// Run with FARO_CHECK_LIVE_FEEDS=1 go test -v -count=1 -parallel=3 ./internal/blocklists -run TestLiveCatalog
// Use the UI's actual catalog and Faro's download limits and parser. Never
// install the results, log listed domains, or contact any host in a list.
func TestLiveCatalog(t *testing.T) {
	if os.Getenv("FARO_CHECK_LIVE_FEEDS") != "1" {
		t.Skip("set FARO_CHECK_LIVE_FEEDS=1 to check public sources")
	}
	cmd := exec.Command("node", "--input-type=module", "-e", `
		import {blocklistCatalog} from "./src/data/blocklists.ts";
		console.log(JSON.stringify(blocklistCatalog));`)
	cmd.Dir = "../../frontend"
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var catalog []struct{ ID, URL string }
	if err := json.Unmarshal(data, &catalog); err != nil || len(catalog) == 0 {
		t.Fatalf("cannot load catalog: %v", err)
	}
	for _, item := range catalog {
		t.Run(item.ID, func(t *testing.T) {
			t.Parallel()
			domains, err := (Refresher{}).download(context.Background(), item.URL)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%d usable domains", len(domains))
		})
	}
}
