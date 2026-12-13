// Phase 1 throwaway probe, not the phase 3 harness: stock SimulateMatch's
// single-game path for a four-deck Commander pod, plus one change, the AI
// decision deadline (Game.AI_TIMEOUT, 5 s by default) set from the command line.
// Output matches `forge sim` closely enough for tools/phase1/repeat.py to parse.
//
// Usage: java -cp <forge jar>:<this dir> SimProbe <aiTimeoutSec> <seed> <clockSec> <d1.dck> <d2.dck> <d3.dck> <d4.dck>
// Run with the Forge install directory as the working directory (res/ is relative).

import java.io.File;
import java.util.ArrayList;
import java.util.Collections;
import java.util.EnumSet;
import java.util.List;
import java.util.Random;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;

import forge.GuiDesktop;
import forge.deck.Deck;
import forge.deck.io.DeckSerializer;
import forge.game.Game;
import forge.game.GameEndReason;
import forge.game.GameLogEntry;
import forge.game.GameRules;
import forge.game.GameType;
import forge.game.Match;
import forge.game.player.RegisteredPlayer;
import forge.gui.GuiBase;
import forge.model.FModel;
import forge.player.GamePlayerUtil;
import forge.util.MyRandom;
import forge.view.TimeLimitedCodeBlock;

public class SimProbe {
    public static void main(String[] args) {
        if (args.length != 7) {
            System.err.println("usage: SimProbe <aiTimeoutSec> <seed> <clockSec> <d1.dck> <d2.dck> <d3.dck> <d4.dck>");
            System.exit(2);
        }
        final int aiTimeout = Integer.parseInt(args[0]);
        final long seed = Long.parseLong(args[1]);
        final int clock = Integer.parseInt(args[2]);

        // As forge.view.Main does before `sim`, minus Sentry crash reporting.
        System.setProperty("java.awt.headless", "true");
        GuiBase.setInterface(new GuiDesktop());
        FModel.initialize(null, null);
        System.out.println("Simulation mode");
        MyRandom.setRandom(new Random(seed));

        final GameRules rules = new GameRules(GameType.Commander);
        rules.setAppliedVariants(EnumSet.of(GameType.Commander));
        rules.setSimTimeout(clock);

        final List<RegisteredPlayer> players = new ArrayList<>();
        for (int i = 0; i < 4; i++) {
            final Deck deck = DeckSerializer.fromFile(new File(args[3 + i]));
            if (deck == null) {
                System.out.println("Could not load deck - " + args[3 + i]);
                System.exit(1);
            }
            final String name = "Ai(" + (i + 1) + ")-" + deck.getName();
            final RegisteredPlayer rp = RegisteredPlayer.forCommander(deck);
            rp.setPlayer(GamePlayerUtil.createAiPlayer(name, i, ""));
            players.add(rp);
        }
        System.out.println("probe: AI_TIMEOUT=" + aiTimeout + " seed " + seed);

        final Match match = new Match(rules, players, "Test");
        final Game game = match.createGame();
        game.setNoGUIUser();
        game.AI_TIMEOUT = aiTimeout;

        final long t0 = System.nanoTime();
        try {
            TimeLimitedCodeBlock.runWithTimeout(() -> match.startGame(game), clock, TimeUnit.SECONDS);
        } catch (TimeoutException e) {
            System.out.println("Stopping slow match as draw");
        } catch (Exception | StackOverflowError e) {
            e.printStackTrace();
        } finally {
            game.setGameOver(GameEndReason.Draw);
        }
        final long ms = (System.nanoTime() - t0) / 1_000_000;

        final List<GameLogEntry> log = game.getGameLog().getLogEntries(null);
        Collections.reverse(log);
        for (GameLogEntry entry : log) {
            System.out.println(entry);
        }
        if (game.getOutcome().isDraw()) {
            System.out.printf("%nGame Result: Game 1 ended in a Draw! Took %d ms.%n", ms);
        } else {
            System.out.printf("%nGame Result: Game 1 ended in %d ms. %s has won!%n%n", ms,
                    game.getOutcome().getWinningLobbyPlayer().getName());
        }
        System.out.flush();
        System.exit(0);
    }
}
