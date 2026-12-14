-- Checks on a worker run's results.sqlite (plans/2026-12-13-phase-4-workers.md).
-- Run by reduce.sh: sqlite3 -cmd ".parameter set @jobs N" results.sqlite < checks.sql
-- Each line: check | got | expected. Expected is a number (must equal),
-- "<x" (must be below), or "(info)". Generic over any plan-made run; the
-- phase 3 specific checks stay in tools/phase4/checks.sql.
.mode list
.separator " | "

-- Every job reduced (reduce refuses a game whose event hash differs from
-- its result line, so this also means every hash matched).
SELECT 'games reduced', COUNT(*), @jobs FROM games;

SELECT 'games with status error', COUNT(*), 0 FROM games WHERE status <> 'ok';

-- plan gives every game of one experiment and arm a distinct seed.
SELECT 'duplicate seeds within an experiment and arm', COUNT(*), 0 FROM (
  SELECT experiment, arm, seed FROM games GROUP BY experiment, arm, seed HAVING COUNT(*) > 1);

-- Balanced strata: each (pod, test seat) has the same number of games
-- within an experiment and arm (canaries are a sample, so left out).
SELECT 'stratum spread (max - min games)', COALESCE(MAX(spread), 0), 0 FROM (
  SELECT MAX(n) - MIN(n) AS spread FROM (
    SELECT experiment, arm, pod, test_seat, COUNT(*) AS n FROM games
    WHERE job_id NOT LIKE '%-canary' GROUP BY experiment, arm, pod, test_seat)
  GROUP BY experiment, arm);

-- Draw-step draws equal own turns (no first-turn skip in multiplayer); a
-- seat that lost in its own turn before drawing is the one exception.
SELECT 'seats with draw-step draws != own turns', COUNT(*), 0 FROM game_seats
WHERE draws_draw_step <> own_turns
  AND NOT (lose_own_turn = own_turns AND draws_draw_step = own_turns - 1);

SELECT 'cards cast from hand never in hand', COUNT(*), 0 FROM game_cards
WHERE casts_from_hand > 0 AND ever_in_hand = 0;

SELECT 'censored rate', ROUND(AVG(censored), 4), '<0.02' FROM games;
SELECT 'censored by reason', COALESCE(GROUP_CONCAT(r, ', '), 'none'), '(info)' FROM (
  SELECT censor_reason || '=' || COUNT(*) AS r FROM games WHERE censored = 1 GROUP BY censor_reason);
SELECT 'end reasons', GROUP_CONCAT(r, ', '), '(info)' FROM (
  SELECT end_reason || '=' || COUNT(*) AS r FROM games GROUP BY end_reason);
