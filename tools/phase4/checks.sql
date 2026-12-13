-- Phase 4 exit checks on the database reduced from phase 3's 110 games.
-- Run: sqlite3 results.sqlite < tools/phase4/checks.sql
-- Each line prints: check | got | expected.
.mode list
.separator " | "

-- 1. Every game reduced (reduce refuses a game whose computed event hash
--    differs from its result line, so 110 rows also means 110 hashes match).
SELECT 'games', COUNT(*), 110 FROM games;

-- 2. Seeds unique within each run (run = job_id prefix). xpos replays seed
--    42 as its first and last game on purpose (cross-position check), so it
--    is the one expected duplicate.
SELECT 'duplicate seeds within a run', COUNT(*), 1 FROM (
  SELECT substr(job_id, 1, instr(job_id, '-') - 1) AS run, seed
  FROM games GROUP BY run, seed HAVING COUNT(*) > 1);

-- 3. The two xpos seed-42 games hash the same (first vs last game of a JVM).
SELECT 'xpos seed 42 distinct hashes', COUNT(DISTINCT events_sha256), 1
FROM games WHERE job_id IN ('xpos-first', 'xpos-last');

-- 4. Draw-step draws equal own turns for each seat (multiplayer has no
--    first-turn skip). A seat that lost during its own turn before its draw
--    step begins a turn without drawing; those are counted separately.
SELECT 'seats with draw-step draws != own turns', COUNT(*), 0 FROM game_seats
WHERE draws_draw_step <> own_turns
  AND NOT (lose_own_turn = own_turns AND draws_draw_step = own_turns - 1);
SELECT 'seats that lost before their last draw step', COUNT(*), '(info)' FROM game_seats
WHERE lose_own_turn = own_turns AND draws_draw_step = own_turns - 1;

-- 5. A-versus-A: aa1 and aa2 replay the same 20 seeds; their per-seed rows
--    must be identical in game_cards, turns and milestones.
CREATE TEMP VIEW aa AS
  SELECT job_id, substr(job_id, 1, 3) AS run, seed FROM games WHERE job_id LIKE 'aa_-%';
SELECT 'aa1 vs aa2 game_cards rows differing', COUNT(*), 0 FROM (
  SELECT a.seed, c.seat, c.slot, c.commander_index, c.ref, c.name, c.start_depth, c.in_opening_7, c.in_kept_hand,
         c.in_hand_by_turn_6, c.ever_in_hand, c.drawn_own_turn, c.drawn_how, c.drawn_by, c.first_cast_own_turn,
         c.casts, c.casts_from_hand, c.mana_spent, c.in_hand_at_end, c.own_turns_on_battlefield,
         c.damage_to_players, c.targeted_by_opponents, c.first_left_battlefield
  FROM game_cards c JOIN aa a USING (job_id) WHERE a.run = 'aa1'
  EXCEPT
  SELECT a.seed, c.seat, c.slot, c.commander_index, c.ref, c.name, c.start_depth, c.in_opening_7, c.in_kept_hand,
         c.in_hand_by_turn_6, c.ever_in_hand, c.drawn_own_turn, c.drawn_how, c.drawn_by, c.first_cast_own_turn,
         c.casts, c.casts_from_hand, c.mana_spent, c.in_hand_at_end, c.own_turns_on_battlefield,
         c.damage_to_players, c.targeted_by_opponents, c.first_left_battlefield
  FROM game_cards c JOIN aa a USING (job_id) WHERE a.run = 'aa2');
SELECT 'aa1 vs aa2 turns rows differing', COUNT(*), 0 FROM (
  SELECT a.seed, t.seat, t.own_turn, t.game_turn, t.lands, t.mana, t.mana_spent, t.hand_size, t.library_size,
         t.creatures, t.power, t.cmdr_castable, t.life, t.opponents_life, t.hand_land, t.hand_ramp, t.hand_draw,
         t.hand_removal, t.hand_wipe, t.hand_counter, t.hand_protection, t.hand_defence, t.hand_threat,
         t.hand_engine, t.hand_utility_land
  FROM turns t JOIN aa a USING (job_id) WHERE a.run = 'aa1'
  EXCEPT
  SELECT a.seed, t.seat, t.own_turn, t.game_turn, t.lands, t.mana, t.mana_spent, t.hand_size, t.library_size,
         t.creatures, t.power, t.cmdr_castable, t.life, t.opponents_life, t.hand_land, t.hand_ramp, t.hand_draw,
         t.hand_removal, t.hand_wipe, t.hand_counter, t.hand_protection, t.hand_defence, t.hand_threat,
         t.hand_engine, t.hand_utility_land
  FROM turns t JOIN aa a USING (job_id) WHERE a.run = 'aa2');
SELECT 'aa1 vs aa2 milestones rows differing', COUNT(*), 0 FROM (
  SELECT a.seed, m.seat, m.milestone_id, m.part, m.kind, m.status, m.own_turn, m.value, m.reason
  FROM milestones m JOIN aa a USING (job_id) WHERE a.run = 'aa1'
  EXCEPT
  SELECT a.seed, m.seat, m.milestone_id, m.part, m.kind, m.status, m.own_turn, m.value, m.reason
  FROM milestones m JOIN aa a USING (job_id) WHERE a.run = 'aa2');
SELECT 'aa1/aa2 row counts (cards, turns, milestones)',
  (SELECT COUNT(*) FROM game_cards JOIN aa USING (job_id) WHERE run = 'aa1') || '/' ||
  (SELECT COUNT(*) FROM game_cards JOIN aa USING (job_id) WHERE run = 'aa2') || ', ' ||
  (SELECT COUNT(*) FROM turns JOIN aa USING (job_id) WHERE run = 'aa1') || '/' ||
  (SELECT COUNT(*) FROM turns JOIN aa USING (job_id) WHERE run = 'aa2') || ', ' ||
  (SELECT COUNT(*) FROM milestones JOIN aa USING (job_id) WHERE run = 'aa1') || '/' ||
  (SELECT COUNT(*) FROM milestones JOIN aa USING (job_id) WHERE run = 'aa2'), 'equal pairs';

-- 6. No casts from nowhere: a card cast from hand was in hand at some point.
SELECT 'cards cast from hand never in hand', COUNT(*), 0 FROM game_cards
WHERE casts_from_hand > 0 AND ever_in_hand = 0;
