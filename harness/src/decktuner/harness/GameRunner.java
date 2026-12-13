package decktuner.harness;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.EnumSet;
import java.util.HashMap;
import java.util.HexFormat;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Random;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;

import forge.deck.Deck;
import forge.deck.DeckSection;
import forge.game.Game;
import forge.game.GameEndReason;
import forge.game.GameOutcome;
import forge.game.GameRules;
import forge.game.GameType;
import forge.game.Match;
import forge.game.player.RegisteredPlayer;
import forge.item.PaperCard;
import forge.util.MyRandom;
import forge.view.TimeLimitedCodeBlock;

/** Plays one job: decks from deck.json, seeding, timeouts, turn cap, outcome. */
final class GameRunner {
    /** events: the game's event lines; result: the result line; recycle: this JVM should not play another game. */
    record Played(byte[] events, Map<String, Object> result, boolean recycle) {}

    private record Built(Deck deck, Recorder.SeatDeck seat) {}

    private final CardResolver resolver;
    private final Map<String, Object> engine;
    private final Map<Path, DeckJson> deckCache = new HashMap<>();
    private final Map<Path, String> shaCache = new HashMap<>();

    GameRunner(CardResolver resolver, Map<String, Object> engine) {
        this.resolver = resolver;
        this.engine = engine;
    }

    Played play(Job job, int jvmGameIndex) throws IOException {
        final GameRules rules = new GameRules(GameType.Commander);
        rules.setAppliedVariants(EnumSet.of(GameType.Commander));
        rules.setSimTimeout(job.clockSec());

        final Pilot pilot = Pilot.named(job.pilot());
        final List<RegisteredPlayer> players = new ArrayList<>();
        final List<Recorder.SeatDeck> seats = new ArrayList<>();
        for (int i = 0; i < 4; i++) {
            final Job.Seat js = job.seats().get(i);
            final Built b = build(i + 1, js.deck());
            final RegisteredPlayer rp = RegisteredPlayer.forCommander(b.deck());
            rp.setPlayer(pilot.seat("Ai(" + (i + 1) + ")-" + b.seat().deck().name, i, js.aiProfile()));
            players.add(rp);
            seats.add(b.seat());
        }

        final Match match = new Match(rules, players, job.jobId());
        final Game game = match.createGame();
        game.setNoGUIUser();
        game.AI_TIMEOUT = job.aiTimeoutSec();
        final Recorder rec = new Recorder(game, job, seats, engine);
        game.subscribeToEvents(rec);

        boolean clockStop = false;
        Throwable error = null;
        final long t0 = System.nanoTime();
        final AiDeadlineWatch watch = new AiDeadlineWatch(game);
        try {
            TimeLimitedCodeBlock.runWithTimeout(() -> {
                // On the game thread: Forge's RNG may be per thread.
                MyRandom.setRandom(new Random(job.seed()));
                match.startGame(game);
            }, job.clockSec(), TimeUnit.SECONDS);
        } catch (TimeoutException e) {
            clockStop = true;
        } catch (Exception | StackOverflowError e) {
            error = e;
        } finally {
            watch.close();
            if (!game.isGameOver()) {
                game.setGameOver(GameEndReason.Draw);
            }
        }
        final long wallMs = (System.nanoTime() - t0) / 1_000_000;
        if (error == null && rec.failure() != null) {
            // A recorder bug: the events are incomplete, so the game counts as an error.
            error = rec.failure();
        }

        final Map<String, Object> result = new LinkedHashMap<>();
        result.put("schema_version", 1);
        result.put("job_id", job.jobId());
        result.put("experiment", job.experiment());
        result.put("arm", job.arm());
        result.put("seed", job.seed());
        if (!rec.started()) {
            result.put("status", "error");
            result.put("error", "game never started" + (error == null ? "" : ": " + error));
            result.put("censored", true);
            result.put("censor_reason", "error");
            result.put("wall_ms", wallMs);
            result.put("jvm_game_index", jvmGameIndex);
            result.put("engine", engine);
            return new Played(new byte[0], result, true);
        }

        final String endReason;
        Integer winner = null;
        if (error != null || clockStop) {
            endReason = "stopped";
        } else if (rec.capHit()) {
            endReason = "turn_cap";
        } else {
            final GameOutcome outcome = game.getOutcome();
            if (outcome == null) {
                endReason = "stopped";
            } else if (outcome.isDraw()) {
                endReason = "draw";
            } else {
                winner = rec.winnerSeat();
                endReason = winner == null ? "draw" : "win";
            }
        }
        final Map<String, Object> end = rec.finish(endReason, winner);
        final String logDir = System.getProperty("decktuner.gamelog");
        if (logDir != null) {
            // Audit aid: Forge's own text log beside the events (never parsed by the tool).
            final List<forge.game.GameLogEntry> log = new ArrayList<>(game.getGameLog().getLogEntries(null));
            java.util.Collections.reverse(log);
            final StringBuilder sb = new StringBuilder();
            for (forge.game.GameLogEntry en : log) {
                sb.append(en).append('\n');
            }
            Files.createDirectories(Path.of(logDir));
            Files.writeString(Path.of(logDir, job.jobId() + ".log"), sb.toString());
        }
        final byte[] events = rec.bytes();

        final boolean aiNear = watch.tripped();
        final boolean censored = error != null || clockStop || aiNear;
        final String censorReason = error != null ? "error" : clockStop ? "clock" : aiNear ? "ai_deadline" : null;

        result.put("status", error == null ? "ok" : "error");
        if (error != null) {
            result.put("error", String.valueOf(error));
        }
        result.put("end_reason", endReason);
        result.put("winner", censored ? null : winner);
        result.put("places", end.get("places"));
        result.put("turns", end.get("t"));
        result.put("censored", censored);
        result.put("censor_reason", censorReason);
        result.put("wall_ms", wallMs);
        result.put("jvm_game_index", jvmGameIndex);
        result.put("events_sha256", HexFormat.of().formatHex(Seeds.sha256(rec.playBytes())));
        result.put("events_bytes", events.length);
        result.put("events_count", rec.lineCount());
        result.put("engine", engine);
        // A stopped or errored game may leave its thread running and sharing
        // Forge's static RNG: never play another game in this JVM.
        return new Played(events, result, error != null || clockStop);
    }

    private Built build(int seat, Path path) throws IOException {
        DeckJson dj = deckCache.get(path);
        if (dj == null) {
            dj = DeckJson.read(path);
            deckCache.put(path, dj);
            shaCache.put(path, HexFormat.of().formatHex(Seeds.sha256(Files.readAllBytes(path))));
        }
        final Deck deck = new Deck(dj.name);
        final List<String> cmdrNames = new ArrayList<>();
        for (DeckJson.Card c : dj.commanders) {
            final PaperCard pc = resolve(dj, c);
            deck.getOrCreate(DeckSection.Commander).add(pc);
            cmdrNames.add(pc.getName());
        }
        final Map<String, List<Integer>> slotsByName = new HashMap<>();
        for (DeckJson.Card c : dj.cards) {
            final PaperCard pc = resolve(dj, c);
            deck.getMain().add(pc);
            slotsByName.computeIfAbsent(pc.getName(), k -> new ArrayList<>()).add(c.slot());
        }
        return new Built(deck, new Recorder.SeatDeck(seat, dj, shaCache.get(path), slotsByName, cmdrNames));
    }

    private PaperCard resolve(DeckJson dj, DeckJson.Card c) throws IOException {
        final PaperCard pc = resolver.resolve(c);
        if (pc == null) {
            throw new IOException(dj.path + ": Forge has no card for " + c.name() + " (run preflight)");
        }
        return pc;
    }
}
