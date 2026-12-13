package decktuner.harness;

import java.io.File;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.TreeMap;

import forge.card.CardAiHints;
import forge.card.CardRules;
import forge.deck.Deck;
import forge.deck.DeckFormat;
import forge.deck.DeckSection;
import forge.deck.io.DeckSerializer;
import forge.item.PaperCard;

/**
 * Can Forge play this deck? Resolves every card through Forge's card
 * database, lists cards whose scripts mark them unplayable for the AI, runs
 * the Commander deck check, and optionally checks a .dck file holds the same
 * cards. The report (schema 1, docs/preflight-json.md) names no Forge
 * classes or script keys.
 */
final class Preflight {
    static final int SCHEMA_VERSION = 1;

    static final String PASS = "pass";
    static final String PROBLEMS = "problems";
    static final String FAIL = "fail";

    private Preflight() {}

    /** One deck's report as an ordered map ready for JSON. */
    static Map<String, Object> check(DeckJson deck, File dck, CardResolver resolver, Map<String, Object> engine) {
        final List<Map<String, Object>> unresolved = new ArrayList<>();
        final Map<String, List<Integer>> flaggedUnplayable = new TreeMap<>();
        final Map<String, List<Integer>> randomExcluded = new TreeMap<>();
        final Deck forgeDeck = new Deck(deck.name);
        int checked = 0;

        final List<DeckJson.Card> all = new ArrayList<>(deck.commanders);
        all.addAll(deck.cards);
        for (DeckJson.Card card : all) {
            checked++;
            final PaperCard pc = resolver.resolve(card);
            if (pc == null) {
                final Map<String, Object> u = new LinkedHashMap<>();
                u.put("name", card.name());
                u.put("slot", card.slot());
                u.put("tried", CardResolver.candidates(card));
                unresolved.add(u);
                continue;
            }
            if (card.isCommander()) {
                forgeDeck.getOrCreate(DeckSection.Commander).add(pc);
            } else {
                forgeDeck.getMain().add(pc);
            }
            final CardRules rules = pc.getRules();
            if (CardAiHints.isRemovedFromAiDecks(rules)) {
                flaggedUnplayable.computeIfAbsent(card.name(), k -> new ArrayList<>()).add(card.slot());
            }
            if (CardAiHints.isRemovedFromRandomDecks(rules)) {
                randomExcluded.computeIfAbsent(card.name(), k -> new ArrayList<>()).add(card.slot());
            }
        }

        // The format check only means something once every card resolved.
        final String conformance = unresolved.isEmpty()
                ? DeckFormat.Commander.getDeckConformanceProblem(forgeDeck)
                : null;

        Map<String, Object> dckResult = null;
        if (dck != null) {
            dckResult = compareDck(forgeDeck, dck);
        }

        final boolean failed = !unresolved.isEmpty() || (dckResult != null && !(Boolean) dckResult.get("match"));
        final boolean problems = conformance != null || !flaggedUnplayable.isEmpty();
        final String status = failed ? FAIL : problems ? PROBLEMS : PASS;

        final Map<String, Object> out = new LinkedHashMap<>();
        out.put("schema_version", SCHEMA_VERSION);
        out.put("deck", deck.name);
        out.put("deck_json", deck.path.toString());
        out.put("engine", engine);
        out.put("status", status);
        out.put("cards_checked", checked);
        out.put("unresolved", unresolved);
        out.put("ai_flagged_unplayable", named(flaggedUnplayable));
        out.put("ai_random_deck_excluded", named(randomExcluded));
        out.put("conformance", conformance);
        out.put("dck", dckResult);
        return out;
    }

    private static List<Map<String, Object>> named(Map<String, List<Integer>> bySlot) {
        final List<Map<String, Object>> out = new ArrayList<>();
        for (Map.Entry<String, List<Integer>> e : bySlot.entrySet()) {
            final Map<String, Object> m = new LinkedHashMap<>();
            m.put("name", e.getKey());
            m.put("slots", e.getValue());
            out.add(m);
        }
        return out;
    }

    /** Card counts by Forge name, command zone and library together. */
    private static Map<String, Integer> counts(Deck deck) {
        final Map<String, Integer> out = new TreeMap<>();
        for (PaperCard pc : deck.getMain().toFlatList()) {
            out.merge(pc.getName(), 1, Integer::sum);
        }
        if (deck.get(DeckSection.Commander) != null) {
            for (PaperCard pc : deck.get(DeckSection.Commander).toFlatList()) {
                out.merge(pc.getName(), 1, Integer::sum);
            }
        }
        return out;
    }

    private static Map<String, Object> compareDck(Deck expected, File dck) {
        final Map<String, Object> out = new LinkedHashMap<>();
        out.put("path", dck.getPath());
        final Deck loaded = dck.isFile() ? DeckSerializer.fromFile(dck) : null;
        if (loaded == null) {
            out.put("match", false);
            out.put("error", "could not load");
            return out;
        }
        final Map<String, Integer> want = counts(expected);
        final Map<String, Integer> got = counts(loaded);
        final List<String> missing = new ArrayList<>();
        final List<String> extra = new ArrayList<>();
        final TreeMap<String, Integer> union = new TreeMap<>(want);
        got.forEach((k, v) -> union.putIfAbsent(k, 0));
        for (String name : union.keySet()) {
            final int w = want.getOrDefault(name, 0);
            final int g = got.getOrDefault(name, 0);
            if (w > g) {
                missing.add((w - g) + " " + name);
            } else if (g > w) {
                extra.add((g - w) + " " + name);
            }
        }
        out.put("match", missing.isEmpty() && extra.isEmpty());
        out.put("missing", missing);
        out.put("extra", extra);
        return out;
    }
}
