package events

import (
	"math"
	"slices"
)

// BudgetBytes is the per-game uncompressed size budget (100 KiB = 102,400
// bytes; docs/events-jsonl.md). The gzipped budget, 15 KB, is checked on whole
// files by the phase 3 exit script.
const BudgetBytes = 102400

// GameStats holds per-game size metrics.
type GameStats struct {
	JobID string
	Seed  int64
	Bytes int
	Lines int
}

// FileStats summarizes per-game size metrics across an event file.
type FileStats struct {
	File        string
	Games       int
	MedianBytes int
	P90Bytes    int
	MaxBytes    int
	OverBudget  int
	PerGame     []GameStats
}

// ComputeStats builds FileStats from per-game stats.
func ComputeStats(file string, perGame []GameStats) FileStats {
	st := FileStats{
		File:    file,
		Games:   len(perGame),
		PerGame: perGame,
	}
	if len(perGame) == 0 {
		return st
	}

	sizes := make([]int, len(perGame))
	for i, gs := range perGame {
		sizes[i] = gs.Bytes
		if gs.Bytes > BudgetBytes {
			st.OverBudget++
		}
	}
	slices.Sort(sizes)

	st.MedianBytes = nearestRankPercentile(sizes, 50)
	st.P90Bytes = nearestRankPercentile(sizes, 90)
	st.MaxBytes = sizes[len(sizes)-1]
	return st
}

// ComputeGameStats extracts a GameStats entry from a Game.
func ComputeGameStats(g *Game) GameStats {
	return GameStats{
		JobID: g.JobID,
		Seed:  g.Seed,
		Bytes: g.Bytes(),
		Lines: g.Lines(),
	}
}

// nearestRankPercentile returns the p-th percentile (0 < p <= 100) from a
// non-empty sorted slice using the nearest-rank definition: ceil(p/100 * n) - 1.
func nearestRankPercentile(sorted []int, p float64) int {
	n := len(sorted)
	idx := int(math.Ceil(p/100.0*float64(n))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= n {
		idx = n - 1
	}
	return sorted[idx]
}
