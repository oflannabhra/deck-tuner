package decktuner.harness;

import java.io.BufferedReader;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.OutputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.zip.GZIPOutputStream;

import com.google.gson.Gson;
import com.google.gson.GsonBuilder;
import com.google.gson.JsonElement;
import com.google.gson.JsonParser;

/**
 * `sim`: plays the jobs not yet in the results file, at most maxGames of
 * them in this JVM. Exit 0 when no job remains, 3 when some do (rerun to
 * continue: that is how the JVM is recycled), 1 on an error.
 */
final class Sim {
    static final int MORE = 3;
    private static final Gson GSON = new GsonBuilder().serializeNulls().disableHtmlEscaping().create();

    private Sim() {}

    static int run(Path jobsFile, Path eventsFile, Path resultsFile, Path deckDir, int maxGames, String host,
            CardResolverFactory boot, Map<String, Object> engine, PrintStream err) throws IOException {
        final List<Job> jobs = Job.readAll(jobsFile, deckDir);
        final Set<String> ids = new HashSet<>();
        for (Job j : jobs) {
            if (!ids.add(j.jobId())) {
                throw new IOException(jobsFile + ": duplicate job_id " + j.jobId());
            }
        }
        final Set<String> done = doneIds(resultsFile);
        final List<Job> pending = new ArrayList<>();
        for (Job j : jobs) {
            if (!done.contains(j.jobId())) {
                pending.add(j);
            }
        }
        err.printf("sim: %d jobs, %d done, %d to play (max %d in this JVM)%n", jobs.size(), done.size(), pending.size(), maxGames);
        if (pending.isEmpty()) {
            return 0;
        }
        final GameRunner runner = new GameRunner(boot.create(), engine);
        int played = 0;
        for (Job job : pending) {
            final GameRunner.Played p = runner.play(job, played + 1);
            final Map<String, Object> r = p.result();
            // Run bookkeeping for the workers' status report; never hashed or compared.
            r.put("end_ms", System.currentTimeMillis());
            if (host != null) {
                r.put("host", host);
            }
            appendEvents(eventsFile, p.events());
            appendLine(resultsFile, GSON.toJson(r));
            played++;
            err.printf("sim: %s seed %d %s winner=%s turns=%s censored=%s %d ms %s bytes%n", job.jobId(), job.seed(),
                    r.get("end_reason"), r.get("winner"), r.get("turns"), r.get("censored"), (Long) r.get("wall_ms"),
                    r.get("events_bytes"));
            final boolean more = played < pending.size();
            if (more && (p.recycle() || played >= maxGames)) {
                return MORE;
            }
        }
        return 0;
    }

    interface CardResolverFactory {
        CardResolver create();
    }

    static Set<String> doneIds(Path resultsFile) throws IOException {
        final Set<String> done = new HashSet<>();
        if (!Files.exists(resultsFile)) {
            return done;
        }
        try (BufferedReader r = Files.newBufferedReader(resultsFile, StandardCharsets.UTF_8)) {
            String line;
            while ((line = r.readLine()) != null) {
                if (line.isBlank()) {
                    continue;
                }
                final JsonElement id = JsonParser.parseString(line).getAsJsonObject().get("job_id");
                if (id != null) {
                    done.add(id.getAsString());
                }
            }
        }
        return done;
    }

    /** One gzip member per game when the name ends .gz, so a killed run leaves whole members. */
    private static void appendEvents(Path file, byte[] events) throws IOException {
        if (events.length == 0) {
            return;
        }
        final Path parent = file.toAbsolutePath().getParent();
        if (parent != null) {
            Files.createDirectories(parent);
        }
        try (OutputStream raw = new FileOutputStream(file.toFile(), true);
                OutputStream out = file.toString().endsWith(".gz") ? new GZIPOutputStream(raw) : raw) {
            out.write(events);
        }
    }

    private static void appendLine(Path file, String line) throws IOException {
        final Path parent = file.toAbsolutePath().getParent();
        if (parent != null) {
            Files.createDirectories(parent);
        }
        try (OutputStream out = new FileOutputStream(file.toFile(), true)) {
            out.write((line + "\n").getBytes(StandardCharsets.UTF_8));
            out.flush();
        }
    }
}
