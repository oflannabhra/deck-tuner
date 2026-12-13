package decktuner.harness;

import java.io.File;
import java.nio.file.Path;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/** Offline check of preflight against a real Forge install and test/fixtures. */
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

        System.err.println(failures == 0 ? "harness self-test: ok" : "harness self-test: " + failures + " failed");
        System.exit(failures == 0 ? 0 : 1);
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
