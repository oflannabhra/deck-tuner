package decktuner.harness;

import java.util.ArrayList;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Set;

import forge.StaticData;
import forge.card.CardDb;
import forge.item.PaperCard;

/**
 * Maps a deck.json card (Scryfall name and face names) to Forge's card.
 * Forge names a split card or room "A // B" and a double-faced, adventure,
 * flip or meld card by its front face, so try the full name, then the faces
 * joined, then each face. Phase 3's sim builds its decks through this too.
 */
final class CardResolver {
    private final CardDb db;

    CardResolver() {
        this.db = StaticData.instance().getCommonCards();
    }

    /** Forge's card for this entry, or null if Forge has none. */
    PaperCard resolve(DeckJson.Card card) {
        for (String candidate : candidates(card)) {
            final PaperCard pc = db.getCard(candidate);
            if (pc != null) {
                return pc;
            }
        }
        return null;
    }

    static List<String> candidates(DeckJson.Card card) {
        final Set<String> names = new LinkedHashSet<>();
        names.add(card.name());
        if (!card.faces().isEmpty()) {
            names.add(String.join(" // ", card.faces()));
            names.addAll(card.faces());
        }
        if (card.name().contains(" // ")) {
            for (String part : card.name().split(" // ")) {
                names.add(part.strip());
            }
        }
        return new ArrayList<>(names);
    }
}
