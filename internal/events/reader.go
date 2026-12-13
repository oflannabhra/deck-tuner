package events

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// Record is a single JSONL event record from an event file.
type Record struct {
	File     string
	Line     int            // 1-based line number in the file
	Raw      []byte         // exact raw line bytes as in the file (including trailing '\n')
	Fields   map[string]any // decoded JSON object (numbers as json.Number)
	K        string         // common field "k"
	T        int            // common field "t" (valid when HasT is true)
	HasT     bool           // whether "t" was present and parsed as an integer
	Ph       string         // common field "ph"
	ParseErr error          // non-nil if the line could not be decoded as a JSON object
}

// Game is a sequence of records from game_start through game_end.
type Game struct {
	File      string
	StartLine int
	EndLine   int
	JobID     string
	Seed      int64
	HasSeed   bool
	HasEnd    bool
	Records   []Record
}

// Bytes returns the total uncompressed byte length of the game's raw lines.
func (g *Game) Bytes() int {
	total := 0
	for _, rec := range g.Records {
		total += len(rec.Raw)
	}
	return total
}

// Lines returns the number of lines (records) in the game.
func (g *Game) Lines() int {
	return len(g.Records)
}

// Reader streams games one at a time from a plain or gzipped JSONL event stream.
type Reader struct {
	name     string
	br       *bufio.Reader
	gz       *gzip.Reader
	closer   io.Closer
	lineNo   int
	pending  *Record // buffered game_start when a previous game ended without game_end
	stray    []Record
	finished bool
}

// Open opens path for streaming games, detecting gzip by either the .gz suffix
// or the gzip magic bytes (0x1f 0x8b).
func Open(path string) (*Reader, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	r, err := NewReader(f, path)
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	r.closer = f
	return r, nil
}

// NewReader creates a streaming event Reader over r. The name is used for error
// reporting and .gz suffix detection; gzip magic bytes are also checked.
func NewReader(r io.Reader, name string) (*Reader, error) {
	br := bufio.NewReader(r)
	peek, err := br.Peek(2)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return nil, err
	}
	isGzipMagic := len(peek) >= 2 && peek[0] == 0x1f && peek[1] == 0x8b
	hasGzSuffix := strings.HasSuffix(strings.ToLower(name), ".gz")

	reader := &Reader{
		name: name,
		br:   br,
	}
	if isGzipMagic || hasGzSuffix {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return nil, fmt.Errorf("gzip %s: %w", name, err)
		}
		reader.gz = gz
		reader.br = bufio.NewReader(gz)
	}
	return reader, nil
}

// Close closes any underlying gzip reader and file handle owned by Reader.
func (r *Reader) Close() error {
	var firstErr error
	if r.gz != nil {
		if err := r.gz.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if r.closer != nil {
		if err := r.closer.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// StrayRecords returns records encountered outside of any game (before the
// first game_start, between game_end and the next game_start, or after the last
// game_end).
func (r *Reader) StrayRecords() []Record {
	return r.stray
}

// NextGame reads and returns the next game from the stream, or (nil, io.EOF)
// when no more games remain. Lines encountered outside a game are recorded in
// StrayRecords so validation can report all errors without aborting.
func (r *Reader) NextGame() (*Game, error) {
	if r.finished {
		return nil, io.EOF
	}

	var game *Game

	if r.pending != nil {
		rec := *r.pending
		r.pending = nil
		game = startGame(r.name, rec)
	}

	for {
		rec, eof, err := r.readRecord()
		if err != nil {
			return nil, err
		}
		if eof {
			r.finished = true
			if game != nil {
				return game, nil
			}
			return nil, io.EOF
		}

		if game == nil {
			if rec.ParseErr == nil && rec.K == "game_start" {
				game = startGame(r.name, rec)
				continue
			}
			r.stray = append(r.stray, rec)
			continue
		}

		// Currently inside a game.
		if rec.ParseErr == nil && rec.K == "game_start" {
			// Previous game never had a game_end; buffer this record for the next game.
			cp := rec
			r.pending = &cp
			return game, nil
		}

		game.Records = append(game.Records, rec)
		game.EndLine = rec.Line
		if rec.ParseErr == nil && rec.K == "game_end" {
			game.HasEnd = true
			return game, nil
		}
	}
}

func startGame(file string, rec Record) *Game {
	g := &Game{
		File:      file,
		StartLine: rec.Line,
		EndLine:   rec.Line,
		Records:   []Record{rec},
	}
	if rec.Fields != nil {
		if jobID, ok := rec.Fields["job_id"].(string); ok {
			g.JobID = jobID
		}
		if seed, ok := asInt64(rec.Fields["seed"]); ok {
			g.Seed = seed
			g.HasSeed = true
		}
	}
	return g
}

func (r *Reader) readRecord() (Record, bool, error) {
	raw, err := r.br.ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return Record{}, false, err
	}
	if len(raw) == 0 && errors.Is(err, io.EOF) {
		return Record{}, true, nil
	}
	r.lineNo++

	rec := Record{
		File: r.name,
		Line: r.lineNo,
		Raw:  raw,
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		rec.ParseErr = errors.New("empty line")
		return rec, false, nil
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil {
		rec.ParseErr = fmt.Errorf("invalid JSON: %w", err)
		return rec, false, nil
	}
	if obj == nil {
		rec.ParseErr = errors.New("expected JSON object, got null")
		return rec, false, nil
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		rec.ParseErr = errors.New("unexpected trailing data after JSON object")
		return rec, false, nil
	}

	rec.Fields = obj
	if k, ok := obj["k"].(string); ok {
		rec.K = k
	}
	if ph, ok := obj["ph"].(string); ok {
		rec.Ph = ph
	}
	if rawT, exists := obj["t"]; exists {
		if t, ok := asInt(rawT); ok {
			rec.T = t
			rec.HasT = true
		}
	}
	return rec, false, nil
}

// ReadFile reads all games from path and checks for structural errors (parse
// errors, stray lines outside games, or missing game_end).
func ReadFile(path string) ([]*Game, error) {
	r, err := Open(path)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return ReadAll(r)
}

// ReadAll reads all games from r and returns an error if any structural or JSON
// parse error is present.
func ReadAll(r *Reader) ([]*Game, error) {
	var games []*Game
	for {
		g, err := r.NextGame()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		for _, rec := range g.Records {
			if rec.ParseErr != nil {
				return nil, ValidationError{File: rec.File, Line: rec.Line, Reason: rec.ParseErr.Error()}
			}
		}
		if !g.HasEnd {
			return nil, ValidationError{File: g.File, Line: g.EndLine, Reason: "missing game_end"}
		}
		games = append(games, g)
	}
	if stray := r.StrayRecords(); len(stray) > 0 {
		rec := stray[0]
		reason := "record outside a game"
		if rec.ParseErr != nil {
			reason = fmt.Sprintf("line outside a game (%s)", rec.ParseErr)
		}
		return nil, ValidationError{File: rec.File, Line: rec.Line, Reason: reason}
	}
	return games, nil
}

func asInt64(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := strconv.ParseInt(string(n), 10, 64)
	if err != nil {
		return 0, false
	}
	return i, true
}

func asInt(v any) (int, bool) {
	i64, ok := asInt64(v)
	if !ok {
		return 0, false
	}
	return int(i64), true
}
