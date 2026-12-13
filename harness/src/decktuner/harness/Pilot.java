package decktuner.harness;

import forge.LobbyPlayer;
import forge.player.GamePlayerUtil;

/**
 * The pilot seam (docs/engine-and-pilot-findings.md §3): who makes a seat's
 * decisions. Schema 1 has one pilot, Forge's own AI. Another pilot would be
 * a PlayerControllerAi subclass behind its own LobbyPlayer factory.
 */
interface Pilot {
    LobbyPlayer seat(String name, int index, String aiProfile);

    static Pilot named(String name) {
        if ("forge".equals(name)) {
            return (n, i, profile) -> GamePlayerUtil.createAiPlayer(n, i, profile == null ? "" : profile);
        }
        throw new IllegalArgumentException("no pilot named " + name);
    }
}
