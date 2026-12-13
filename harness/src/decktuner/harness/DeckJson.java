package decktuner.harness;

import java.io.IOException;
import java.io.Reader;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;

import com.google.gson.JsonArray;
import com.google.gson.JsonElement;
import com.google.gson.JsonObject;
import com.google.gson.JsonParser;

/**
 * The parts of deck.json (schema 1, docs/deck-json.md) the harness reads:
 * the deck name, the command zone, and the 99 by slot. Unknown fields are
 * ignored so the Go side can add fields without a harness change.
 */
final class DeckJson {
    static final int SCHEMA_VERSION = 1;

    record Card(String name, List<String> faces, int slot) {
        /** slot is 0 for a commander. */
        boolean isCommander() {
            return slot == 0;
        }
    }

    final Path path;
    final String name;
    final List<Card> commanders;
    final List<Card> cards;

    private DeckJson(Path path, String name, List<Card> commanders, List<Card> cards) {
        this.path = path;
        this.name = name;
        this.commanders = commanders;
        this.cards = cards;
    }

    static DeckJson read(Path path) throws IOException {
        final JsonObject root;
        try (Reader r = Files.newBufferedReader(path, StandardCharsets.UTF_8)) {
            root = JsonParser.parseReader(r).getAsJsonObject();
        } catch (IllegalStateException | com.google.gson.JsonParseException e) {
            throw new IOException(path + ": not a JSON object: " + e.getMessage(), e);
        }
        final int version = intField(root, "schema_version", path);
        if (version != SCHEMA_VERSION) {
            throw new IOException(path + ": schema_version " + version + ", harness reads " + SCHEMA_VERSION);
        }
        final String name = stringField(root, "name", path);
        final List<Card> commanders = cards(root, "commanders", false, path);
        final List<Card> cards = cards(root, "cards", true, path);
        if (commanders.isEmpty()) {
            throw new IOException(path + ": no commanders");
        }
        return new DeckJson(path, name, commanders, cards);
    }

    private static List<Card> cards(JsonObject root, String key, boolean slotted, Path path) throws IOException {
        final JsonElement el = root.get(key);
        if (el == null || !el.isJsonArray()) {
            throw new IOException(path + ": missing array " + key);
        }
        final List<Card> out = new ArrayList<>();
        for (JsonElement e : (JsonArray) el) {
            final JsonObject o = e.getAsJsonObject();
            final String name = stringField(o, "name", path);
            final List<String> faces = new ArrayList<>();
            final JsonElement f = o.get("faces");
            if (f != null && f.isJsonArray()) {
                for (JsonElement fe : f.getAsJsonArray()) {
                    faces.add(fe.getAsString());
                }
            }
            final int slot = slotted ? intField(o, "slot", path) : 0;
            if (slotted && slot < 1) {
                throw new IOException(path + ": " + name + " has slot " + slot);
            }
            out.add(new Card(name, Collections.unmodifiableList(faces), slot));
        }
        return Collections.unmodifiableList(out);
    }

    private static String stringField(JsonObject o, String key, Path path) throws IOException {
        final JsonElement e = o.get(key);
        if (e == null || !e.isJsonPrimitive()) {
            throw new IOException(path + ": missing string " + key);
        }
        return e.getAsString();
    }

    private static int intField(JsonObject o, String key, Path path) throws IOException {
        final JsonElement e = o.get(key);
        if (e == null || !e.isJsonPrimitive()) {
            throw new IOException(path + ": missing number " + key);
        }
        return e.getAsInt();
    }
}
