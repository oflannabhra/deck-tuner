package decktuner.harness;

import java.io.File;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/**
 * Offline check of preflight and sim against a real Forge install,
 * test/fixtures and the committed decks/json (args: forge dir, fixtures dir,
 * repo root).
 */
public final class SelfTest {
    private static int failures;

    public static void main(String[] args) throws Exception {
        final File forge = new File(args[0]);
        final Path fixtures = Path.of(args[1]);
        ForgeBoot.boot(forge);
        final CardResolver resolver = new CardResolver();
        final Map<String, Object> engine = new LinkedHashMap<>();

        final Map<String, Object> flagged = Preflight.check(
                DeckJson.read(fixtures.resolve("flagged.deck.json")),
                fixtures.resolve("flagged.dck").toFile(), resolver, engine);
        expect("flagged: status problems", "problems".equals(flagged.get("status")), flagged);
        expect("flagged: nothing unresolved (MDFC, split, room, basics)", list(flagged, "unresolved").isEmpty(), flagged);
        expect("flagged: Viscera Seer is AI-unplayable", names(flagged, "ai_flagged_unplayable").contains("Viscera Seer"), flagged);
        expect("flagged: Plains is not flagged", !names(flagged, "ai_flagged_unplayable").contains("Plains"), flagged);
        expect("flagged: conformance names the deck size", flagged.get("conformance") != null, flagged);
        expect("flagged: .dck matches", Boolean.TRUE.equals(((Map<?, ?>) flagged.get("dck")).get("match")), flagged);

        final Map<String, Object> bad = Preflight.check(
                DeckJson.read(fixtures.resolve("unresolved.deck.json")),
                fixtures.resolve("unresolved.dck").toFile(), resolver, engine);
        expect("unresolved: status fail", "fail".equals(bad.get("status")), bad);
        expect("unresolved: Sol Rnig listed", list(bad, "unresolved").size() == 1
                && "Sol Rnig".equals(((Map<?, ?>) list(bad, "unresolved").get(0)).get("name")), bad);
        expect("unresolved: no conformance check", bad.get("conformance") == null, bad);
        expect("unresolved: .dck mismatch found", Boolean.FALSE.equals(((Map<?, ?>) bad.get("dck")).get("match")), bad);

        // sim: documented seed derivation (docs/jobs-jsonl.md), then a two-round
        // capped game played twice in one JVM must give the same events.
        expect("mix(42, post-setup) matches the documented value", Seeds.postSetup(42) == -2304351949568612785L, engine);
        expect("mix(42, library, 1) matches the documented value", Seeds.mix(42, "library", 1) == -6656000513627593261L, engine);
        final Path repo = Path.of(args.length > 2 ? args[2] : "..");
        final Job job = Job.parse(Files.readString(fixtures.resolve("jobs/smoke.jsonl"), StandardCharsets.UTF_8).strip(), repo);
        final GameRunner runner = new GameRunner(resolver, engine);
        final GameRunner.Played first = runner.play(job, 1);
        final GameRunner.Played second = runner.play(job, 2);
        final Map<String, Object> r1 = first.result();
        expect("sim: two-round cap ends the game as turn_cap", "turn_cap".equals(r1.get("end_reason")), r1);
        expect("sim: capped game has no winner and is not censored",
                r1.get("winner") == null && Boolean.FALSE.equals(r1.get("censored")), r1);
        expect("sim: game #1 and game #2 in one JVM hash the same",
                r1.get("events_sha256").equals(second.result().get("events_sha256")), second.result());
        final String head = new String(first.events(), StandardCharsets.UTF_8).lines().findFirst().orElse("");
        expect("sim: events start with game_start", head.startsWith("{\"k\":\"game_start\""), r1);
        expect("sim: seat 1 library is the documented order",
                head.contains("\"library\":" + Seeds.libraryOrder(42, 1, slots(repo.resolve("decks/json/the-council-of-four.deck.json")))
                        .toString().replace(" ", "")), r1);

        System.err.println(failures == 0 ? "harness self-test: ok" : "harness self-test: " + failures + " failed");
        System.exit(failures == 0 ? 0 : 1);
    }

    private static List<Integer> slots(Path deck) throws java.io.IOException {
        return DeckJson.read(deck).cards.stream().map(DeckJson.Card::slot).sorted().toList();
    }

    private static List<?> list(Map<String, Object> r, String key) {
        return (List<?>) r.get(key);
    }

    private static List<Object> names(Map<String, Object> r, String key) {
        return list(r, key).stream().map(m -> ((Map<?, ?>) m).get("name")).map(Object.class::cast).toList();
    }

    private static void expect(String what, boolean ok, Map<String, Object> report) {
        System.err.println((ok ? "ok    " : "FAIL  ") + what);
        if (!ok) {
            failures++;
            System.err.println("      " + report);
        }
    }
}
