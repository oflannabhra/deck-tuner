package decktuner.harness;

import java.util.Locale;

import forge.game.card.CounterType;
import forge.game.phase.PhaseType;
import forge.game.player.GameLossReason;
import forge.game.zone.ZoneType;

/** Forge enums to the event schema's own words (docs/events-jsonl.md). */
final class Vocab {
    private Vocab() {}

    static String phase(PhaseType p) {
        if (p == null) {
            return "setup";
        }
        return switch (p) {
            case UNTAP -> "untap";
            case UPKEEP -> "upkeep";
            case DRAW -> "draw";
            case MAIN1 -> "main1";
            case COMBAT_BEGIN -> "combat";
            case COMBAT_DECLARE_ATTACKERS -> "attack";
            case COMBAT_DECLARE_BLOCKERS -> "block";
            case COMBAT_FIRST_STRIKE_DAMAGE -> "first_strike";
            case COMBAT_DAMAGE -> "damage";
            case COMBAT_END -> "combat_end";
            case MAIN2 -> "main2";
            case END_OF_TURN -> "end";
            case CLEANUP -> "cleanup";
        };
    }

    static String zone(ZoneType z) {
        if (z == null) {
            return "other";
        }
        return switch (z) {
            case Library -> "library";
            case Hand -> "hand";
            case Battlefield -> "battlefield";
            case Graveyard -> "graveyard";
            case Exile -> "exile";
            case Command -> "command";
            case Stack -> "stack";
            default -> "other";
        };
    }

    static String loss(GameLossReason r) {
        if (r == null) {
            return "other";
        }
        return switch (r) {
            case LifeReachedZero -> "life";
            case CommanderDamage -> "commander_damage";
            case Poisoned -> "poison";
            case Milled -> "draw_empty";
            case Conceded -> "conceded";
            case OpponentWon -> "other_won";
            case SpellEffect -> "effect";
            default -> "other";
        };
    }

    /** Lowercase, letters and digits only: P1P1 -> p1p1, LOYALTY -> loyalty. */
    static String counter(CounterType t) {
        final String raw = t instanceof Enum<?> e ? e.name() : t.getName();
        final String s = raw.toLowerCase(Locale.ROOT).replaceAll("[^a-z0-9]", "");
        return s.isEmpty() ? "other" : s;
    }
}
