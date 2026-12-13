package cards

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// DefaultIndexURL is Scryfall's oracle-cards bulk data metadata endpoint.
	DefaultIndexURL = "https://api.scryfall.com/bulk-data/oracle-cards"
	// UserAgent is sent to Scryfall endpoints.
	UserAgent = "deck-tuner/0.1"
	// SymlinkName is the stable symlink pointing at the latest dated bulk file.
	SymlinkName = "oracle-cards.jsonl.gz"
	// IndexFileName is the metadata JSON stored beside the downloaded bulk file.
	IndexFileName = "index.json"
)

// BulkIndex represents the subset of fields we read from Scryfall's bulk-data index JSON.
type BulkIndex struct {
	Object           string `json:"object"`
	ID               string `json:"id"`
	Type             string `json:"type"`
	UpdatedAt        string `json:"updated_at"`
	URI              string `json:"uri"`
	Name             string `json:"name"`
	Description      string `json:"description"`
	JSONLDownloadURI string `json:"jsonl_download_uri"`
	CompressedSize   int64  `json:"compressed_size"`
}

// FetchOptions configures FetchBulk.
type FetchOptions struct {
	Dir      string
	IndexURL string
	Client   *http.Client
}

// FetchResult summarizes a completed bulk download.
type FetchResult struct {
	Index       BulkIndex
	DataPath    string
	IndexPath   string
	SymlinkPath string
	LineCount   int
	Bytes       int64
}

// DefaultBulkDir returns ~/.local/share/deck-tuner/scryfall.
func DefaultBulkDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".local", "share", "deck-tuner", "scryfall"), nil
}

// DefaultBulkPath returns ~/.local/share/deck-tuner/scryfall/oracle-cards.jsonl.gz.
func DefaultBulkPath() (string, error) {
	dir, err := DefaultBulkDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, SymlinkName), nil
}

// FetchBulk downloads Scryfall's oracle-cards bulk index and gzipped JSONL file
// into opts.Dir, writes index.json beside it, and updates the oracle-cards.jsonl.gz symlink.
// It makes exactly one request for the index and one request for the data file (no retries).
func FetchBulk(ctx context.Context, opts FetchOptions) (*FetchResult, error) {
	dir := opts.Dir
	if dir == "" {
		var err error
		dir, err = DefaultBulkDir()
		if err != nil {
			return nil, err
		}
	}
	indexURL := opts.IndexURL
	if indexURL == "" {
		indexURL = DefaultIndexURL
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create bulk directory %s: %w", dir, err)
	}

	rawIndex, index, err := fetchIndex(ctx, client, indexURL)
	if err != nil {
		return nil, err
	}

	dateStr, err := bulkDate(index.UpdatedAt)
	if err != nil {
		return nil, err
	}

	dataName := fmt.Sprintf("oracle-cards-%s.jsonl.gz", dateStr)
	dataPath := filepath.Join(dir, dataName)
	indexPath := filepath.Join(dir, IndexFileName)
	symlinkPath := filepath.Join(dir, SymlinkName)

	written, lineCount, err := downloadAndCount(ctx, client, index.JSONLDownloadURI, dir, dataPath)
	if err != nil {
		return nil, err
	}

	if err := writeFileAtomic(dir, indexPath, ensureTrailingNewline(rawIndex)); err != nil {
		return nil, fmt.Errorf("write %s: %w", indexPath, err)
	}

	if err := updateSymlink(dir, symlinkPath, dataName); err != nil {
		return nil, fmt.Errorf("update symlink %s -> %s: %w", symlinkPath, dataName, err)
	}

	return &FetchResult{
		Index:       index,
		DataPath:    dataPath,
		IndexPath:   indexPath,
		SymlinkPath: symlinkPath,
		LineCount:   lineCount,
		Bytes:       written,
	}, nil
}

func fetchIndex(ctx context.Context, client *http.Client, indexURL string) ([]byte, BulkIndex, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, indexURL, nil)
	if err != nil {
		return nil, BulkIndex{}, fmt.Errorf("build index request: %w", err)
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, BulkIndex{}, fmt.Errorf("GET %s: %w", indexURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, BulkIndex{}, fmt.Errorf("GET %s: unexpected HTTP status %s", indexURL, resp.Status)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, BulkIndex{}, fmt.Errorf("read index body: %w", err)
	}

	var idx BulkIndex
	if err := json.Unmarshal(raw, &idx); err != nil {
		return nil, BulkIndex{}, fmt.Errorf("decode bulk index JSON: %w", err)
	}
	if strings.TrimSpace(idx.JSONLDownloadURI) == "" {
		return nil, BulkIndex{}, errors.New("bulk index missing jsonl_download_uri")
	}
	return raw, idx, nil
}

func bulkDate(updatedAt string) (string, error) {
	if strings.TrimSpace(updatedAt) == "" {
		return "", errors.New("bulk index missing updated_at")
	}
	ts, err := time.Parse(time.RFC3339Nano, updatedAt)
	if err != nil {
		return "", fmt.Errorf("parse updated_at %q: %w", updatedAt, err)
	}
	return ts.UTC().Format("2006-01-02"), nil
}

func downloadAndCount(ctx context.Context, client *http.Client, downloadURL, dir, destPath string) (int64, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return 0, 0, fmt.Errorf("build download request: %w", err)
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return 0, 0, fmt.Errorf("GET %s: %w", downloadURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, 0, fmt.Errorf("GET %s: unexpected HTTP status %s", downloadURL, resp.Status)
	}

	tmp, err := os.CreateTemp(dir, ".oracle-cards-*.tmp")
	if err != nil {
		return 0, 0, fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	written, err := io.Copy(tmp, resp.Body)
	if err != nil {
		_ = tmp.Close()
		return 0, 0, fmt.Errorf("download bulk file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return 0, 0, fmt.Errorf("close temp bulk file: %w", err)
	}

	lineCount, err := countGzipLines(tmpName)
	if err != nil {
		return 0, 0, fmt.Errorf("verify downloaded gzip %s: %w", downloadURL, err)
	}

	if err := os.Rename(tmpName, destPath); err != nil {
		return 0, 0, fmt.Errorf("rename bulk file into place: %w", err)
	}
	cleanup = false
	return written, lineCount, nil
}

func countGzipLines(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return 0, err
	}
	defer gz.Close()

	r := bufio.NewReaderSize(gz, 256*1024)
	count := 0
	for {
		line, err := r.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			count++
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, err
		}
	}
	return count, nil
}

func writeFileAtomic(dir, destPath string, data []byte) error {
	tmp, err := os.CreateTemp(dir, ".index-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, destPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func updateSymlink(dir, symlinkPath, target string) error {
	tmpLink := filepath.Join(dir, fmt.Sprintf(".%s.%d.tmp", SymlinkName, os.Getpid()))
	_ = os.Remove(tmpLink)
	if err := os.Symlink(target, tmpLink); err != nil {
		return err
	}
	if err := os.Rename(tmpLink, symlinkPath); err != nil {
		_ = os.Remove(tmpLink)
		return err
	}
	return nil
}

func ensureTrailingNewline(b []byte) []byte {
	trimmed := bytes.TrimRight(b, "\r\n")
	out := make([]byte, len(trimmed)+1)
	copy(out, trimmed)
	out[len(trimmed)] = '\n'
	return out
}

// ReadBulkIndex reads index.json sitting beside bulkPath if it exists.
// If index.json does not exist, it returns (BulkIndex{}, false, nil).
func ReadBulkIndex(bulkPath string) (BulkIndex, bool, error) {
	resolved := bulkPath
	if r, err := filepath.EvalSymlinks(bulkPath); err == nil {
		resolved = r
	}
	for _, dir := range uniqueDirs(filepath.Dir(bulkPath), filepath.Dir(resolved)) {
		idxPath := filepath.Join(dir, IndexFileName)
		raw, err := os.ReadFile(idxPath)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return BulkIndex{}, false, fmt.Errorf("read %s: %w", idxPath, err)
		}
		var idx BulkIndex
		if err := json.Unmarshal(raw, &idx); err != nil {
			return BulkIndex{}, false, fmt.Errorf("decode %s: %w", idxPath, err)
		}
		// index.json describes the latest fetch only. A dated file from an
		// earlier fetch must not inherit its date: report no index instead.
		if !indexMatchesFile(idx, resolved) {
			return BulkIndex{}, false, nil
		}
		return idx, true, nil
	}
	return BulkIndex{}, false, nil
}

// indexMatchesFile reports whether a bulk file named oracle-cards-<date>.jsonl.gz
// carries the index's updated_at date. Files not named that way (fixtures, a
// hand-placed .jsonl) are taken to match.
func indexMatchesFile(idx BulkIndex, bulkPath string) bool {
	base := filepath.Base(bulkPath)
	const prefix = "oracle-cards-"
	if !strings.HasPrefix(base, prefix) {
		return true
	}
	fileDate, _, ok := strings.Cut(strings.TrimPrefix(base, prefix), ".")
	if !ok {
		return true
	}
	idxDate, err := bulkDate(idx.UpdatedAt)
	if err != nil {
		return false
	}
	return fileDate == idxDate
}

func uniqueDirs(dirs ...string) []string {
	var out []string
	seen := make(map[string]bool, len(dirs))
	for _, d := range dirs {
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return out
}
