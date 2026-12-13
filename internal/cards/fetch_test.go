package cards

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFetchBulk(t *testing.T) {
	var gzBuf bytes.Buffer
	gzw := gzip.NewWriter(&gzBuf)
	_, err := gzw.Write([]byte(
		`{"name":"Sol Ring","id":"1","oracle_id":"o1","layout":"normal","type_line":"Artifact","cmc":1,"color_identity":[],"games":["paper"],"legalities":{"commander":"legal"}}` + "\n" +
			`{"name":"Island","id":"2","oracle_id":"o2","layout":"normal","type_line":"Basic Land — Island","cmc":0,"color_identity":["U"],"games":["paper"],"legalities":{"commander":"legal"}}` + "\n" +
			`{"name":"Arcane Signet","id":"3","oracle_id":"o3","layout":"normal","type_line":"Artifact","cmc":2,"color_identity":[],"games":["paper"],"legalities":{"commander":"legal"}}` + "\n",
	))
	if err != nil {
		t.Fatalf("write gzip payload: %v", err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatalf("close gzip payload: %v", err)
	}
	gzBytes := gzBuf.Bytes()

	var indexHits, dataHits atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != UserAgent {
			t.Errorf("User-Agent = %q, want %q", got, UserAgent)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q, want %q", got, "application/json")
		}
		switch r.URL.Path {
		case "/bulk-data/oracle-cards":
			indexHits.Add(1)
			idx := BulkIndex{
				Object:           "bulk_data",
				ID:               "test-id",
				Type:             "oracle_cards",
				UpdatedAt:        "2026-12-12T22:02:43.775+00:00",
				URI:              srv.URL + "/bulk-data/oracle-cards",
				Name:             "Oracle Cards",
				JSONLDownloadURI: srv.URL + "/oracle-cards.jsonl.gz",
				CompressedSize:   int64(len(gzBytes)),
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(idx)
		case "/oracle-cards.jsonl.gz":
			dataHits.Add(1)
			w.Header().Set("Content-Type", "application/gzip")
			_, _ = w.Write(gzBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	res, err := FetchBulk(context.Background(), FetchOptions{
		Dir:      dir,
		IndexURL: srv.URL + "/bulk-data/oracle-cards",
		Client:   srv.Client(),
	})
	if err != nil {
		t.Fatalf("FetchBulk failed: %v", err)
	}

	if indexHits.Load() != 1 || dataHits.Load() != 1 {
		t.Fatalf("hits = (index=%d, data=%d), want (1, 1)", indexHits.Load(), dataHits.Load())
	}
	if res.LineCount != 3 {
		t.Errorf("LineCount = %d, want 3", res.LineCount)
	}
	wantData := filepath.Join(dir, "oracle-cards-2026-12-12.jsonl.gz")
	if res.DataPath != wantData {
		t.Errorf("DataPath = %q, want %q", res.DataPath, wantData)
	}
	if _, err := os.Stat(wantData); err != nil {
		t.Fatalf("data file missing: %v", err)
	}

	target, err := os.Readlink(filepath.Join(dir, SymlinkName))
	if err != nil {
		t.Fatalf("readlink: %v", err)
	}
	if target != "oracle-cards-2026-12-12.jsonl.gz" {
		t.Errorf("symlink target = %q, want %q", target, "oracle-cards-2026-12-12.jsonl.gz")
	}

	idx, ok, err := ReadBulkIndex(filepath.Join(dir, SymlinkName))
	if err != nil || !ok {
		t.Fatalf("ReadBulkIndex = (%+v, %v, %v), want ok", idx, ok, err)
	}
	if idx.Type != "oracle_cards" || idx.UpdatedAt != "2026-12-12T22:02:43.775+00:00" {
		t.Errorf("unexpected index metadata: %+v", idx)
	}
}

func TestFetchBulkNoRetryOnError(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer srv.Close()

	_, err := FetchBulk(context.Background(), FetchOptions{
		Dir:      t.TempDir(),
		IndexURL: srv.URL + "/bulk-data/oracle-cards",
		Client:   srv.Client(),
	})
	if err == nil {
		t.Fatal("expected error on HTTP 429")
	}
	if !strings.Contains(err.Error(), "429") {
		t.Errorf("error %q should mention HTTP 429", err.Error())
	}
	if hits.Load() != 1 {
		t.Errorf("hits = %d, want 1 (no retries)", hits.Load())
	}
}

func TestReadBulkIndexIgnoresOlderDatedFile(t *testing.T) {
	dir := t.TempDir()
	index := `{"type":"oracle_cards","updated_at":"2026-12-12T22:02:43.775+00:00"}`
	if err := os.WriteFile(filepath.Join(dir, IndexFileName), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		file   string
		wantOK bool
	}{
		{"oracle-cards-2026-12-12.jsonl.gz", true},
		{"oracle-cards-2026-11-01.jsonl.gz", false},
		{"fixture.jsonl", true},
	} {
		path := filepath.Join(dir, tc.file)
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		_, ok, err := ReadBulkIndex(path)
		if err != nil || ok != tc.wantOK {
			t.Errorf("ReadBulkIndex(%s) ok=%v err=%v, want ok=%v", tc.file, ok, err, tc.wantOK)
		}
	}
}
