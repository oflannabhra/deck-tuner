package events

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
)

// ValidationError describes a single schema or structural error in an event file.
type ValidationError struct {
	File   string
	Line   int
	Reason string
}

func (e ValidationError) Error() string {
	if e.File != "" {
		return fmt.Sprintf("%s:%d: %s", e.File, e.Line, e.Reason)
	}
	return fmt.Sprintf("line %d: %s", e.Line, e.Reason)
}

var (
	deckCardRefRe = regexp.MustCompile(`^[1-4]\.([1-9][0-9]?|c[12])$`)
	tokenRefRe    = regexp.MustCompile(`^t[1-9][0-9]*$`)
	extraRefRe    = regexp.MustCompile(`^x[1-9][0-9]*$`)
)

// IsValidRef reports whether s matches one of the three schema 1 card ref
// patterns: deck/commander (<seat>.<slot> or <seat>.c1/c2), token (t<n>), or
// extra (x<n>).
func IsValidRef(s string) bool {
	return deckCardRefRe.MatchString(s) || tokenRefRe.MatchString(s) || extraRefRe.MatchString(s)
}

var validPhases = map[string]bool{
	"setup":        true,
	"untap":        true,
	"upkeep":       true,
	"draw":         true,
	"main1":        true,
	"combat":       true,
	"attack":       true,
	"block":        true,
	"first_strike": true,
	"damage":       true,
	"combat_end":   true,
	"main2":        true,
	"end":          true,
	"cleanup":      true,
}

var validZones = map[string]bool{
	"library":     true,
	"hand":        true,
	"battlefield": true,
	"graveyard":   true,
	"exile":       true,
	"command":     true,
	"other":       true,
}

var validCastFromZones = map[string]bool{
	"hand":      true,
	"command":   true,
	"exile":     true,
	"graveyard": true,
	"library":   true,
	"other":     true,
}

var validLoseReasons = map[string]bool{
	"life":             true,
	"commander_damage": true,
	"poison":           true,
	"draw_empty":       true,
	"conceded":         true,
	"other_won":        true,
	"effect":           true,
	"other":            true,
}

var validEndReasons = map[string]bool{
	"win":      true,
	"draw":     true,
	"turn_cap": true,
	"stopped":  true,
}

// ValidateFile opens, streams, validates, and computes stats for path.
// It returns an error only for I/O or gzip decompression failures; schema and
// structural errors are returned in the ValidationError slice.
func ValidateFile(path string) (FileStats, []ValidationError, error) {
	r, err := Open(path)
	if err != nil {
		return FileStats{File: path}, nil, err
	}
	defer r.Close()
	return ValidateReader(r)
}

// ValidateReader streams all games from r, validating every record and
// collecting per-game stats in a single pass.
func ValidateReader(r *Reader) (FileStats, []ValidationError, error) {
	var perGame []GameStats
	var errs []ValidationError

	for {
		g, err := r.NextGame()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return ComputeStats(r.name, perGame), errs, err
		}
		perGame = append(perGame, ComputeGameStats(g))
		errs = append(errs, ValidateGame(g)...)
	}

	for _, rec := range r.StrayRecords() {
		reason := "line outside a game"
		if rec.ParseErr != nil {
			reason = fmt.Sprintf("line outside a game (%s)", rec.ParseErr)
		} else if rec.K != "" {
			reason = fmt.Sprintf("record %q outside a game", rec.K)
		}
		errs = append(errs, ValidationError{File: rec.File, Line: rec.Line, Reason: reason})
	}

	slices.SortStableFunc(errs, func(a, b ValidationError) int {
		return cmp.Compare(a.Line, b.Line)
	})

	return ComputeStats(r.name, perGame), errs, nil
}

// ValidateGame validates all records of a single game according to schema 1.
func ValidateGame(g *Game) []ValidationError {
	var errs []ValidationError
	addErr := func(line int, format string, args ...any) {
		errs = append(errs, ValidationError{
			File:   g.File,
			Line:   line,
			Reason: fmt.Sprintf(format, args...),
		})
	}

	if len(g.Records) == 0 {
		addErr(g.StartLine, "empty game")
		return errs
	}

	if g.Records[0].ParseErr != nil || g.Records[0].K != "game_start" {
		addErr(g.Records[0].Line, "game must start with game_start")
	}

	prevT := -1
	for i, rec := range g.Records {
		if rec.ParseErr != nil {
			addErr(rec.Line, "%s", rec.ParseErr)
			continue
		}

		rawK, ok := rec.Fields["k"]
		if !ok {
			addErr(rec.Line, `missing required key "k"`)
			continue
		}
		k, ok := rawK.(string)
		if !ok || k == "" {
			addErr(rec.Line, `key "k" must be a non-empty string`)
			continue
		}

		if k == "game_start" {
			if i != 0 {
				addErr(rec.Line, "unexpected game_start inside a game")
			}
			errs = append(errs, validateGameStart(rec)...)
			continue
		}

		// All records other than game_start require a non-negative, non-decreasing t.
		tVal, tErr := requireNonNegInt(rec.Fields, "t")
		if tErr != "" {
			addErr(rec.Line, "%s", tErr)
		} else {
			if prevT >= 0 && tVal < prevT {
				addErr(rec.Line, `"t" decreased from %d to %d`, prevT, tVal)
			}
			if tVal > prevT {
				prevT = tVal
			}
		}

		if k == "game_end" {
			errs = append(errs, validateGameEnd(rec)...)
			continue
		}

		// All records except game_start and game_end require ph.
		ph, phErr := requireString(rec.Fields, "ph")
		if phErr != "" {
			addErr(rec.Line, "%s", phErr)
		} else if !validPhases[ph] {
			addErr(rec.Line, `invalid phase %q`, ph)
		}

		errs = append(errs, validateKindFields(rec, k)...)
	}

	if !g.HasEnd {
		addErr(g.EndLine, "missing game_end")
	}

	return errs
}

func validateGameStart(rec Record) []ValidationError {
	var errs []ValidationError
	fail := func(format string, args ...any) {
		errs = append(errs, ValidationError{File: rec.File, Line: rec.Line, Reason: fmt.Sprintf(format, args...)})
	}
	m := rec.Fields

	if sv, errMsg := requireInt(m, "schema_version"); errMsg != "" {
		fail("%s", errMsg)
	} else if sv != 1 {
		fail(`"schema_version" must be 1, got %d`, sv)
	}

	if jobID, errMsg := requireString(m, "job_id"); errMsg != "" {
		fail("%s", errMsg)
	} else if jobID == "" {
		fail(`"job_id" must be non-empty`)
	}

	if _, errMsg := requireInt64(m, "seed"); errMsg != "" {
		fail("%s", errMsg)
	}

	if _, errMsg := requireNonNegInt(m, "turn_limit_rounds"); errMsg != "" {
		fail("%s", errMsg)
	}

	if engRaw, ok := m["engine"]; !ok {
		fail(`missing required key "engine"`)
	} else if eng, ok := engRaw.(map[string]any); !ok {
		fail(`"engine" must be an object`)
	} else {
		for _, field := range []string{"name", "version", "build", "java"} {
			if _, errMsg := requireString(eng, field); errMsg != "" {
				fail("engine.%s", errMsg)
			}
		}
	}

	if errMsg := requireSeat(m, "first_seat"); errMsg != "" {
		fail("%s", errMsg)
	}

	if seatsRaw, ok := m["seats"]; !ok {
		fail(`missing required key "seats"`)
	} else if seats, ok := seatsRaw.([]any); !ok {
		fail(`"seats" must be an array`)
	} else if len(seats) != 4 {
		fail(`"seats" must have 4 entries, got %d`, len(seats))
	} else {
		seenSeats := map[int]bool{}
		for idx, item := range seats {
			so, ok := item.(map[string]any)
			if !ok {
				fail("seats[%d] must be an object", idx)
				continue
			}
			seatNum, errMsg := requireSeatValue(so, "seat")
			if errMsg != "" {
				fail("seats[%d]: %s", idx, errMsg)
			} else if seenSeats[seatNum] {
				fail("seats[%d]: duplicate seat %d", idx, seatNum)
			} else {
				seenSeats[seatNum] = true
			}
			for _, field := range []string{"deck", "deck_sha256"} {
				if _, errMsg := requireString(so, field); errMsg != "" {
					fail("seats[%d]: %s", idx, errMsg)
				}
			}
			if errMsg := requireStringArray(so, "commanders"); errMsg != "" {
				fail("seats[%d]: %s", idx, errMsg)
			}
			if libRaw, ok := so["library"]; !ok {
				fail(`seats[%d]: missing required key "library"`, idx)
			} else if lib, ok := libRaw.([]any); !ok {
				fail(`seats[%d]: "library" must be an array`, idx)
			} else {
				for li, elem := range lib {
					slotNum, ok := asInt(elem)
					if !ok || slotNum < 1 || slotNum > 99 {
						fail("seats[%d].library[%d]: must be an integer 1-99", idx, li)
						break
					}
				}
			}
		}
	}

	return errs
}

func validateGameEnd(rec Record) []ValidationError {
	var errs []ValidationError
	fail := func(format string, args ...any) {
		errs = append(errs, ValidationError{File: rec.File, Line: rec.Line, Reason: fmt.Sprintf(format, args...)})
	}
	m := rec.Fields

	if er, errMsg := requireString(m, "end_reason"); errMsg != "" {
		fail("%s", errMsg)
	} else if !validEndReasons[er] {
		fail(`invalid "end_reason" %q`, er)
	}

	if wRaw, ok := m["winner"]; !ok {
		fail(`missing required key "winner"`)
	} else if wRaw != nil {
		w, ok := asInt(wRaw)
		if !ok || w < 1 || w > 4 {
			fail(`"winner" must be a seat (1-4) or null`)
		}
	}

	if pRaw, ok := m["places"]; !ok {
		fail(`missing required key "places"`)
	} else if places, ok := pRaw.([]any); !ok {
		fail(`"places" must be an array`)
	} else if len(places) != 4 {
		fail(`"places" must have 4 entries, got %d`, len(places))
	} else {
		seen := map[int]bool{}
		for idx, elem := range places {
			seat, ok := asInt(elem)
			if !ok || seat < 1 || seat > 4 {
				fail("places[%d] must be a seat (1-4)", idx)
			} else if seen[seat] {
				fail("places[%d]: duplicate seat %d", idx, seat)
			} else {
				seen[seat] = true
			}
		}
	}

	if _, errMsg := requireNonNegInt(m, "rounds"); errMsg != "" {
		fail("%s", errMsg)
	}

	return errs
}

func validateKindFields(rec Record, k string) []ValidationError {
	var errs []ValidationError
	fail := func(format string, args ...any) {
		errs = append(errs, ValidationError{File: rec.File, Line: rec.Line, Reason: fmt.Sprintf(format, args...)})
	}
	check := func(errMsg string) {
		if errMsg != "" {
			fail("%s", errMsg)
		}
	}
	m := rec.Fields

	switch k {
	case "opening":
		if hRaw, ok := m["hands"]; !ok {
			fail(`missing required key "hands"`)
		} else if hands, ok := hRaw.([]any); !ok {
			fail(`"hands" must be an array`)
		} else if len(hands) != 4 {
			fail(`"hands" must have 4 entries, got %d`, len(hands))
		} else {
			for i, h := range hands {
				if errMsg := validateRefSlice(h, fmt.Sprintf("hands[%d]", i)); errMsg != "" {
					fail("%s", errMsg)
				}
			}
		}
		if mRaw, ok := m["mulligans"]; !ok {
			fail(`missing required key "mulligans"`)
		} else if mulls, ok := mRaw.([]any); !ok {
			fail(`"mulligans" must be an array`)
		} else if len(mulls) != 4 {
			fail(`"mulligans" must have 4 entries, got %d`, len(mulls))
		} else {
			for i, elem := range mulls {
				v, ok := asInt(elem)
				if !ok || v < 0 {
					fail("mulligans[%d] must be a non-negative integer", i)
				}
			}
		}

	case "turn":
		check(requireSeat(m, "seat"))
		if own, errMsg := requireInt(m, "own"); errMsg != "" {
			fail("%s", errMsg)
		} else if own < 1 {
			fail(`"own" must be >= 1, got %d`, own)
		}

	case "snap":
		check(requireSeat(m, "seat"))
		if _, errMsg := requireNonNegInt(m, "lands"); errMsg != "" {
			fail("%s", errMsg)
		}
		if _, errMsg := requireNonNegInt(m, "mana"); errMsg != "" {
			fail("%s", errMsg)
		}
		check(requireRefArray(m, "hand"))
		if _, errMsg := requireNonNegInt(m, "lib"); errMsg != "" {
			fail("%s", errMsg)
		}
		if _, errMsg := requireNonNegInt(m, "creatures"); errMsg != "" {
			fail("%s", errMsg)
		}
		if _, errMsg := requireInt(m, "power"); errMsg != "" {
			fail("%s", errMsg)
		}
		check(requireBool(m, "cmdr_castable"))
		if lRaw, ok := m["life"]; !ok {
			fail(`missing required key "life"`)
		} else if life, ok := lRaw.([]any); !ok {
			fail(`"life" must be an array`)
		} else if len(life) != 4 {
			fail(`"life" must have 4 entries, got %d`, len(life))
		} else {
			for i, elem := range life {
				if elem == nil {
					continue
				}
				if _, ok := asInt(elem); !ok {
					fail("life[%d] must be an integer or null", i)
				}
			}
		}

	case "draw":
		check(requireSeat(m, "seat"))
		check(requireRef(m, "c"))
		check(requireNullableRef(m, "by"))

	case "zone":
		check(requireRef(m, "c"))
		if from, errMsg := requireString(m, "from"); errMsg != "" {
			fail("%s", errMsg)
		} else if !validZones[from] {
			fail(`invalid zone "from" %q`, from)
		}
		if to, errMsg := requireString(m, "to"); errMsg != "" {
			fail("%s", errMsg)
		} else if !validZones[to] {
			fail(`invalid zone "to" %q`, to)
		}
		check(requireNullableRef(m, "by"))
		if nameRaw, exists := m["name"]; exists && nameRaw != nil {
			if _, ok := nameRaw.(string); !ok {
				fail(`"name" must be a string`)
			}
		}

	case "card":
		check(requireRef(m, "c"))
		if c, ok := m["c"].(string); ok && deckCardRefRe.MatchString(c) {
			fail(`"card" introduces t or x refs only, got %q`, c)
		}
		check(requireSeat(m, "seat"))
		if _, errMsg := requireString(m, "name"); errMsg != "" {
			fail("%s", errMsg)
		}

	case "shuffle":
		check(requireSeat(m, "seat"))
		check(requireNullableRef(m, "by"))

	case "land":
		check(requireSeat(m, "seat"))
		check(requireRef(m, "c"))

	case "cast":
		check(requireSeat(m, "seat"))
		check(requireRef(m, "c"))
		if from, errMsg := requireString(m, "from"); errMsg != "" {
			fail("%s", errMsg)
		} else if !validCastFromZones[from] {
			fail(`invalid cast "from" zone %q`, from)
		}
		if _, errMsg := requireNonNegInt(m, "mv"); errMsg != "" {
			fail("%s", errMsg)
		}
		if xRaw, ok := m["x"]; ok && xRaw != nil {
			x, ok := asInt(xRaw)
			if !ok || x < 0 {
				fail(`"x" must be a non-negative integer or null`)
			}
		}
		if _, errMsg := requireNonNegInt(m, "paid"); errMsg != "" {
			fail("%s", errMsg)
		}
		check(optionalBool(m, "free"))
		check(optionalBool(m, "copy"))
		check(optionalTargets(m, "targets"))
		if _, exists := m["cmdr_owner_hand"]; exists {
			check(requireRefArray(m, "cmdr_owner_hand"))
		}
		if nameRaw, exists := m["name"]; exists && nameRaw != nil {
			if _, ok := nameRaw.(string); !ok {
				fail(`"name" must be a string`)
			}
		}

	case "activate":
		check(requireSeat(m, "seat"))
		check(requireRef(m, "c"))
		if _, errMsg := requireNonNegInt(m, "paid"); errMsg != "" {
			fail("%s", errMsg)
		}
		check(optionalTargets(m, "targets"))
		if _, exists := m["cmdr_owner_hand"]; exists {
			check(requireRefArray(m, "cmdr_owner_hand"))
		}

	case "trigger":
		check(requireSeat(m, "seat"))
		check(requireRef(m, "c"))
		check(optionalTargets(m, "targets"))
		if _, exists := m["cmdr_owner_hand"]; exists {
			check(requireRefArray(m, "cmdr_owner_hand"))
		}

	case "fizzled":
		check(requireRef(m, "c"))

	case "countered":
		check(requireRef(m, "c"))

	case "attack":
		check(requireSeat(m, "seat"))
		if aRaw, ok := m["attackers"]; !ok {
			fail(`missing required key "attackers"`)
		} else if attackers, ok := aRaw.([]any); !ok {
			fail(`"attackers" must be an array`)
		} else {
			for i, item := range attackers {
				pair, ok := item.([]any)
				if !ok || len(pair) != 2 {
					fail("attackers[%d] must be a [attacker, defender] pair", i)
					continue
				}
				att, ok := pair[0].(string)
				if !ok || !IsValidRef(att) {
					fail("attackers[%d][0] must be a valid card ref", i)
				}
				if !isValidTarget(pair[1]) {
					fail("attackers[%d][1] must be a seat (1-4) or valid card ref", i)
				}
			}
		}

	case "block":
		if bRaw, ok := m["blocks"]; !ok {
			fail(`missing required key "blocks"`)
		} else if blocks, ok := bRaw.([]any); !ok {
			fail(`"blocks" must be an array`)
		} else {
			for i, item := range blocks {
				pair, ok := item.([]any)
				if !ok || len(pair) != 2 {
					fail("blocks[%d] must be a [blocker, attacker] pair", i)
					continue
				}
				for j := 0; j < 2; j++ {
					ref, ok := pair[j].(string)
					if !ok || !IsValidRef(ref) {
						fail("blocks[%d][%d] must be a valid card ref", i, j)
					}
				}
			}
		}

	case "damage":
		check(requireRef(m, "src"))
		check(requireSeat(m, "to"))
		if _, errMsg := requireNonNegInt(m, "n"); errMsg != "" {
			fail("%s", errMsg)
		}
		check(requireBool(m, "combat"))

	case "life":
		check(requireSeat(m, "seat"))
		if _, errMsg := requireInt(m, "from"); errMsg != "" {
			fail("%s", errMsg)
		}
		if _, errMsg := requireInt(m, "to"); errMsg != "" {
			fail("%s", errMsg)
		}
		check(requireNullableRef(m, "by"))

	case "token":
		check(requireSeat(m, "seat"))
		check(requireRef(m, "c"))
		if _, errMsg := requireString(m, "name"); errMsg != "" {
			fail("%s", errMsg)
		}
		if _, errMsg := requireString(m, "types"); errMsg != "" {
			fail("%s", errMsg)
		}
		check(requireNullableRef(m, "by"))

	case "counter":
		check(requireRef(m, "c"))
		if typ, errMsg := requireString(m, "type"); errMsg != "" {
			fail("%s", errMsg)
		} else if typ == "" {
			fail(`"type" must be a non-empty string`)
		}
		if _, errMsg := requireNonNegInt(m, "from"); errMsg != "" {
			fail("%s", errMsg)
		}
		if _, errMsg := requireNonNegInt(m, "to"); errMsg != "" {
			fail("%s", errMsg)
		}

	case "sacrifice":
		check(requireSeat(m, "seat"))
		check(requireRef(m, "c"))
		if cRaw, ok := m["cost"]; !ok {
			fail(`missing required key "cost"`)
		} else if cRaw != nil {
			if _, ok := cRaw.(bool); !ok {
				fail(`"cost" must be a boolean or null`)
			}
		}

	case "lose":
		check(requireSeat(m, "seat"))
		if reason, errMsg := requireString(m, "reason"); errMsg != "" {
			fail("%s", errMsg)
		} else if !validLoseReasons[reason] {
			fail(`invalid lose "reason" %q`, reason)
		}

	default:
		fail("unknown record kind %q", k)
	}

	return errs
}

func requireString(m map[string]any, key string) (string, string) {
	v, ok := m[key]
	if !ok {
		return "", fmt.Sprintf("missing required key %q", key)
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Sprintf("key %q must be a string", key)
	}
	return s, ""
}

func requireInt64(m map[string]any, key string) (int64, string) {
	v, ok := m[key]
	if !ok {
		return 0, fmt.Sprintf("missing required key %q", key)
	}
	n, ok := asInt64(v)
	if !ok {
		return 0, fmt.Sprintf("key %q must be an integer", key)
	}
	return n, ""
}

func requireInt(m map[string]any, key string) (int, string) {
	n, errMsg := requireInt64(m, key)
	return int(n), errMsg
}

func requireNonNegInt(m map[string]any, key string) (int, string) {
	n, errMsg := requireInt(m, key)
	if errMsg != "" {
		return 0, errMsg
	}
	if n < 0 {
		return 0, fmt.Sprintf("key %q must be a non-negative integer, got %d", key, n)
	}
	return n, ""
}

func requireBool(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok {
		return fmt.Sprintf("missing required key %q", key)
	}
	if _, ok := v.(bool); !ok {
		return fmt.Sprintf("key %q must be a boolean", key)
	}
	return ""
}

func requireSeatValue(m map[string]any, key string) (int, string) {
	n, errMsg := requireInt(m, key)
	if errMsg != "" {
		return 0, errMsg
	}
	if n < 1 || n > 4 {
		return 0, fmt.Sprintf("key %q must be a seat (1-4), got %d", key, n)
	}
	return n, ""
}

func requireSeat(m map[string]any, key string) string {
	_, errMsg := requireSeatValue(m, key)
	return errMsg
}

func requireRef(m map[string]any, key string) string {
	s, errMsg := requireString(m, key)
	if errMsg != "" {
		return errMsg
	}
	if !IsValidRef(s) {
		return fmt.Sprintf("key %q has invalid card ref %q", key, s)
	}
	return ""
}

// requireNullableRef accepts a missing key, null, or a valid card ref
// (schema 1 omits "by" when no card caused the event).
func requireNullableRef(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok {
		return ""
	}
	if v == nil {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return fmt.Sprintf("key %q must be a card ref string or null", key)
	}
	if !IsValidRef(s) {
		return fmt.Sprintf("key %q has invalid card ref %q", key, s)
	}
	return ""
}

func requireStringArray(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok {
		return fmt.Sprintf("missing required key %q", key)
	}
	arr, ok := v.([]any)
	if !ok {
		return fmt.Sprintf("key %q must be an array", key)
	}
	for i, elem := range arr {
		if _, ok := elem.(string); !ok {
			return fmt.Sprintf("%s[%d] must be a string", key, i)
		}
	}
	return ""
}

func requireRefArray(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok {
		return fmt.Sprintf("missing required key %q", key)
	}
	return validateRefSlice(v, key)
}

func validateRefSlice(v any, label string) string {
	arr, ok := v.([]any)
	if !ok {
		return fmt.Sprintf("%q must be an array", label)
	}
	for i, elem := range arr {
		s, ok := elem.(string)
		if !ok || !IsValidRef(s) {
			return fmt.Sprintf("%s[%d] has invalid card ref %v", label, i, elem)
		}
	}
	return ""
}

func isValidTarget(v any) bool {
	if s, ok := v.(string); ok {
		return IsValidRef(s)
	}
	if seat, ok := asInt(v); ok {
		return seat >= 1 && seat <= 4
	}
	return false
}

// optionalBool accepts a missing key or a boolean (schema 1 writes some
// flags only when true).
func optionalBool(m map[string]any, key string) string {
	if _, ok := m[key]; !ok {
		return ""
	}
	return requireBool(m, key)
}

// optionalTargets accepts a missing key (no targets) or a valid targets array.
func optionalTargets(m map[string]any, key string) string {
	if _, ok := m[key]; !ok {
		return ""
	}
	return requireTargets(m, key)
}

func requireTargets(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok {
		return fmt.Sprintf("missing required key %q", key)
	}
	arr, ok := v.([]any)
	if !ok {
		return fmt.Sprintf("key %q must be an array", key)
	}
	for i, elem := range arr {
		if !isValidTarget(elem) {
			return fmt.Sprintf("%s[%d] must be a seat (1-4) or valid card ref", key, i)
		}
	}
	return ""
}
