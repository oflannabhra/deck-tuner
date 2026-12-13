package decktuner.harness;

import java.util.ArrayList;
import java.util.List;

import forge.game.Game;
import forge.game.player.Player;
import forge.util.AITimeoutTracker;

/**
 * Forge's AI swallows a decision deadline expiry (AiController catches
 * AITimeoutTracker.Expired) and plays on with a partial answer, which breaks
 * repeatability. The tracker's slots are a static map readable from any
 * thread, so this daemon polls each player's slot and flags the game when a
 * decision comes within 10% of its deadline (an expiry itself can be missed
 * between polls; a near-miss cannot).
 */
final class AiDeadlineWatch implements AutoCloseable {
    static final float NEAR = 0.10f;
    private static final long POLL_MS = 250;

    private final Thread thread;
    private volatile boolean stop;
    private volatile boolean tripped;

    AiDeadlineWatch(Game game) {
        final List<Long> keys = new ArrayList<>();
        for (Player p : game.getPlayers()) {
            keys.add(AITimeoutTracker.key(game.getId(), p.getId()));
        }
        thread = new Thread(() -> {
            while (!stop) {
                for (long key : keys) {
                    final float f = AITimeoutTracker.getRemainingFraction(key);
                    if (f >= 0f && f < NEAR) {
                        tripped = true;
                    }
                }
                try {
                    Thread.sleep(POLL_MS);
                } catch (InterruptedException e) {
                    return;
                }
            }
        }, "ai-deadline-watch");
        thread.setDaemon(true);
        thread.start();
    }

    boolean tripped() {
        return tripped;
    }

    @Override
    public void close() {
        stop = true;
        thread.interrupt();
    }
}
