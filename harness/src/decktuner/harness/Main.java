package decktuner.harness;

import java.io.File;
import java.io.IOException;
import java.io.PrintStream;
import java.io.Writer;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

import com.google.gson.Gson;
import com.google.gson.GsonBuilder;

import forge.util.BuildInfo;

/**
 * deck-tuner's Java harness: the only code that talks to Forge.
 * Subcommands: preflight (phase 2), sim (phase 3).
 */
public final class Main {
    static final String DEFAULT_FORGE_DIR = System.getProperty("user.home") + "/.local/share/deck-tuner/forge-2.0.16";

    private static final String USAGE = String.join("\n",
            "usage: harness preflight [--forge-dir DIR] [--out-dir DIR] [--dck-dir DIR] DECK.deck.json...",
            "       harness sim --jobs JOBS.jsonl --events FILE[.gz] --results FILE [--deck-dir DIR] [--max-games N] [--host NAME] [--forge-dir DIR]",
            "",
            "preflight  check that Forge can play each deck: every card resolves, which cards",
            "           flagged as unplayable by the AI, the Commander deck check. Writes <name>.preflight.json",
            "           to --out-dir (default: beside each deck.json). With --dck-dir, also checks",
            "           DIR/<name>.dck holds the same cards. Exit 1 if any deck fails.",
            "",
            "sim        play the jobs (docs/jobs-jsonl.md) not yet in --results, at most --max-games",
            "           (default 100) in this JVM. Appends event records (docs/events-jsonl.md) to --events",
            "           and one result line per game to --results. Exit 0 when no job remains, 3 when",
            "           some do (rerun to continue; this recycles the JVM). --host is copied to each",
            "           result line (which machine played it).",
            "",
            "--forge-dir defaults to $FORGE_DIR, then " + DEFAULT_FORGE_DIR + ".");

    private Main() {}

    public static void main(String[] args) {
        // Forge prints to stdout while it boots; keep our own output on a
        // stream nothing else writes to.
        final PrintStream out = new PrintStream(new java.io.FileOutputStream(java.io.FileDescriptor.out), true, StandardCharsets.UTF_8);
        final PrintStream err = System.err;
        if (args.length == 0 || args[0].equals("-h") || args[0].equals("--help")) {
            out.println(USAGE);
            System.exit(args.length == 0 ? 2 : 0);
        }
        int code;
        try {
            code = switch (args[0]) {
                case "preflight" -> preflight(slice(args), err);
                case "sim" -> sim(slice(args), err);
                default -> {
                    err.println("unknown subcommand: " + args[0]);
                    err.println(USAGE);
                    yield 2;
                }
            };
        } catch (UsageException e) {
            err.println(e.getMessage());
            err.println(USAGE);
            code = 2;
        } catch (IOException | RuntimeException e) {
            err.println("error: " + e.getMessage());
            code = 1;
        }
        System.exit(code);
    }

    private static int preflight(List<String> args, PrintStream err) throws IOException {
        String forgeDir = System.getenv().getOrDefault("FORGE_DIR", DEFAULT_FORGE_DIR);
        Path outDir = null;
        Path dckDir = null;
        final List<Path> decks = new ArrayList<>();
        for (int i = 0; i < args.size(); i++) {
            final String a = args.get(i);
            switch (a) {
                case "--forge-dir" -> forgeDir = value(args, ++i, a);
                case "--out-dir" -> outDir = Path.of(value(args, ++i, a));
                case "--dck-dir" -> dckDir = Path.of(value(args, ++i, a));
                default -> {
                    if (a.startsWith("-")) {
                        throw new UsageException("unknown flag: " + a);
                    }
                    decks.add(Path.of(a));
                }
            }
        }
        if (decks.isEmpty()) {
            throw new UsageException("preflight: no deck.json given");
        }
        // Read every deck before the slow boot so a typo fails fast.
        final List<DeckJson> parsed = new ArrayList<>();
        for (Path p : decks) {
            parsed.add(DeckJson.read(p));
        }

        final File forge = new File(forgeDir);
        ForgeBoot.boot(forge);
        final CardResolver resolver = new CardResolver();
        final Map<String, Object> engine = engine(forge);

        final Gson gson = new GsonBuilder().setPrettyPrinting().serializeNulls().disableHtmlEscaping().create();
        int code = 0;
        for (DeckJson deck : parsed) {
            final File dck = dckDir == null ? null : dckDir.resolve(deck.name + ".dck").toFile();
            final Map<String, Object> report = Preflight.check(deck, dck, resolver, engine);
            final Path dir = outDir != null ? outDir : deck.path.toAbsolutePath().getParent();
            Files.createDirectories(dir);
            final Path target = dir.resolve(deck.name + ".preflight.json");
            try (Writer w = Files.newBufferedWriter(target, StandardCharsets.UTF_8)) {
                gson.toJson(report, w);
                w.write("\n");
            }
            err.println(summary(report) + "  -> " + target);
            if (Preflight.FAIL.equals(report.get("status"))) {
                code = 1;
            }
        }
        return code;
    }

    private static int sim(List<String> args, PrintStream err) throws IOException {
        String forgeDir = System.getenv().getOrDefault("FORGE_DIR", DEFAULT_FORGE_DIR);
        Path jobs = null;
        Path events = null;
        Path results = null;
        Path deckDir = null;
        int maxGames = 100;
        String host = null;
        for (int i = 0; i < args.size(); i++) {
            final String a = args.get(i);
            switch (a) {
                case "--forge-dir" -> forgeDir = value(args, ++i, a);
                case "--jobs" -> jobs = Path.of(value(args, ++i, a));
                case "--events" -> events = Path.of(value(args, ++i, a));
                case "--results" -> results = Path.of(value(args, ++i, a));
                case "--deck-dir" -> deckDir = Path.of(value(args, ++i, a));
                case "--host" -> host = value(args, ++i, a);
                case "--max-games" -> {
                    try {
                        maxGames = Integer.parseInt(value(args, ++i, a));
                    } catch (NumberFormatException e) {
                        throw new UsageException("--max-games needs a number");
                    }
                    if (maxGames < 1) {
                        throw new UsageException("--max-games must be at least 1");
                    }
                }
                default -> throw new UsageException("sim: unexpected argument: " + a);
            }
        }
        if (jobs == null || events == null || results == null) {
            throw new UsageException("sim needs --jobs, --events and --results");
        }
        final File forge = new File(forgeDir);
        return Sim.run(jobs, events, results, deckDir, maxGames, host, () -> {
            ForgeBoot.boot(forge);
            return new CardResolver();
        }, engine(forge), err);
    }

    static Map<String, Object> engine(File forge) {
        final Map<String, Object> engine = new LinkedHashMap<>();
        engine.put("name", "forge");
        engine.put("version", BuildInfo.getVersionString());
        engine.put("build", ForgeBoot.build(forge));
        engine.put("java", System.getProperty("java.version"));
        return engine;
    }

    @SuppressWarnings("unchecked")
    private static String summary(Map<String, Object> r) {
        final int unresolved = ((List<Object>) r.get("unresolved")).size();
        final int flagged = ((List<Object>) r.get("ai_flagged_unplayable")).size();
        final Object conf = r.get("conformance");
        String s = String.format("%-28s %-8s unresolved=%d ai_flagged_unplayable=%d", r.get("deck"), r.get("status"), unresolved, flagged);
        if (conf != null) {
            s += " conformance=\"" + conf + "\"";
        }
        final Object dck = r.get("dck");
        if (dck instanceof Map<?, ?> m && !Boolean.TRUE.equals(m.get("match"))) {
            s += " dck_mismatch";
        }
        return s;
    }

    private static String value(List<String> args, int i, String flag) {
        if (i >= args.size()) {
            throw new UsageException(flag + " needs a value");
        }
        return args.get(i);
    }

    private static List<String> slice(String[] args) {
        final List<String> out = new ArrayList<>();
        for (int i = 1; i < args.length; i++) {
            out.add(args[i]);
        }
        return out;
    }

    static final class UsageException extends RuntimeException {
        UsageException(String msg) {
            super(msg);
        }
    }
}
