package decktuner.harness;

import java.util.ArrayList;
import java.util.Collection;
import java.util.Comparator;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

/**
 * Forge card id -> event ref ("<seat>.<slot>", "<seat>.c1", "t<n>", "x<n>").
 * Forge ids drift across games in one JVM, refs do not.
 */
final class Refs {
    private final Map<Integer, String> byId = new HashMap<>();
    private int tokens;
    private int others;

    void bind(int cardId, String ref) {
        byId.put(cardId, ref);
    }

    /** The ref already bound to this card id, or null. */
    String known(int cardId) {
        return byId.get(cardId);
    }

    /** Binds a new token or other ref; the caller writes its introducing record. */
    String fresh(int cardId, boolean token) {
        final String ref = token ? "t" + (++tokens) : "x" + (++others);
        byId.put(cardId, ref);
        return ref;
    }

    /** Deck refs by seat then slot (commanders after the 99), then t, then x. */
    static final Comparator<String> ORDER = Comparator.comparingLong(Refs::sortKey);

    static List<String> sorted(Collection<String> refs) {
        final List<String> out = new ArrayList<>(refs);
        out.sort(ORDER);
        return out;
    }

    private static long sortKey(String ref) {
        final char c0 = ref.charAt(0);
        if (c0 == 't') {
            return 10_000_000L + Long.parseLong(ref.substring(1));
        }
        if (c0 == 'x') {
            return 20_000_000L + Long.parseLong(ref.substring(1));
        }
        final int dot = ref.indexOf('.');
        final long seat = Long.parseLong(ref.substring(0, dot));
        final String rest = ref.substring(dot + 1);
        final long n = rest.charAt(0) == 'c' ? 1000 + Long.parseLong(rest.substring(1)) : Long.parseLong(rest);
        return seat * 10_000L + n;
    }
}
