package decktuner.harness;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.regex.Pattern;

import com.google.gson.JsonArray;
import com.google.gson.JsonElement;
import com.google.gson.JsonObject;
import com.google.gson.JsonParser;

/** One line of jobs.jsonl, schema 1 (docs/jobs-jsonl.md). */
record Job(String jobId, String experiment, String arm, long seed, List<Seat> seats,
        int turnLimitRounds, int clockSec, int aiTimeoutSec, String pilot) {

    static final int SCHEMA_VERSION = 1;
    private static final Pattern JOB_ID = Pattern.compile("[A-Za-z0-9._-]+");

    record Seat(Path deck, String aiProfile) {}

    static List<Job> readAll(Path file, Path deckDir) throws IOException {
        final List<Job> jobs = new ArrayList<>();
        int n = 0;
        for (String line : Files.readAllLines(file, StandardCharsets.UTF_8)) {
            n++;
            if (line.isBlank()) {
                continue;
            }
            try {
                jobs.add(parse(line, deckDir));
            } catch (IllegalArgumentException | IllegalStateException | ClassCastException e) {
                throw new IOException(file + ":" + n + ": " + e.getMessage(), e);
            }
        }
        return jobs;
    }

    static Job parse(String line, Path deckDir) {
        final JsonObject o = JsonParser.parseString(line).getAsJsonObject();
        final int version = req(o, "schema_version").getAsInt();
        if (version != SCHEMA_VERSION) {
            throw new IllegalArgumentException("schema_version " + version + ", sim reads " + SCHEMA_VERSION);
        }
        final String jobId = req(o, "job_id").getAsString();
        if (!JOB_ID.matcher(jobId).matches()) {
            throw new IllegalArgumentException("bad job_id: " + jobId);
        }
        if (o.has("placements")) {
            throw new IllegalArgumentException("placements is reserved for forced placement; sim schema 1 does not run it");
        }
        final JsonElement seatsEl = req(o, "seats");
        final JsonArray seatsArr = seatsEl.getAsJsonArray();
        if (seatsArr.size() != 4) {
            throw new IllegalArgumentException("seats must have 4 entries, has " + seatsArr.size());
        }
        final List<Seat> seats = new ArrayList<>();
        for (JsonElement e : seatsArr) {
            final JsonObject s = e.getAsJsonObject();
            Path deck = Path.of(req(s, "deck").getAsString());
            if (!deck.isAbsolute() && deckDir != null) {
                deck = deckDir.resolve(deck);
            }
            seats.add(new Seat(deck, opt(s, "ai_profile", "")));
        }
        final String pilot = opt(o, "pilot", "forge");
        if (!pilot.equals("forge")) {
            throw new IllegalArgumentException("pilot " + pilot + ": schema 1 has only forge");
        }
        return new Job(jobId, opt(o, "experiment", ""), opt(o, "arm", ""), req(o, "seed").getAsLong(),
                Collections.unmodifiableList(seats),
                optInt(o, "turn_limit_rounds", 30), optInt(o, "clock_sec", 600), optInt(o, "ai_timeout_sec", 300), pilot);
    }

    private static JsonElement req(JsonObject o, String key) {
        final JsonElement e = o.get(key);
        if (e == null || e.isJsonNull()) {
            throw new IllegalArgumentException("missing " + key);
        }
        return e;
    }

    private static String opt(JsonObject o, String key, String def) {
        final JsonElement e = o.get(key);
        return e == null || e.isJsonNull() ? def : e.getAsString();
    }

    private static int optInt(JsonObject o, String key, int def) {
        final JsonElement e = o.get(key);
        if (e == null || e.isJsonNull()) {
            return def;
        }
        final int v = e.getAsInt();
        if (v <= 0) {
            throw new IllegalArgumentException(key + " must be positive");
        }
        return v;
    }
}
