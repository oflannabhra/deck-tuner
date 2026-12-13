package events

import (
	"crypto/sha256"
	"encoding/hex"
)

// Hash returns the lowercase hex SHA-256 over the raw bytes of the game's
// lines after game_start (which names the job), concatenated: events_sha256
// in docs/events-jsonl.md.
func Hash(g *Game) string {
	h := sha256.New()
	for i, rec := range g.Records {
		if i == 0 && rec.K == "game_start" {
			continue
		}
		h.Write(rec.Raw)
	}
	return hex.EncodeToString(h.Sum(nil))
}
