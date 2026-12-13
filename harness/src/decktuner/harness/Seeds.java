package decktuner.harness;

import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.Random;

/** Seed derivation from docs/jobs-jsonl.md "Determinism". */
final class Seeds {
    private Seeds() {}

    /** SHA-256 over the parts joined with '/', first 8 bytes big-endian. */
    static long mix(Object... parts) {
        final StringBuilder sb = new StringBuilder();
        for (int i = 0; i < parts.length; i++) {
            if (i > 0) {
                sb.append('/');
            }
            sb.append(parts[i]);
        }
        return ByteBuffer.wrap(sha256(sb.toString().getBytes(StandardCharsets.UTF_8)), 0, 8).getLong();
    }

    /** Seat's library order, top first, as slot numbers. */
    static List<Integer> libraryOrder(long seed, int seat, List<Integer> slotsAscending) {
        final List<Integer> order = new ArrayList<>(slotsAscending);
        Collections.shuffle(order, new Random(mix(seed, "library", seat)));
        return order;
    }

    static long postSetup(long seed) {
        return mix(seed, "post-setup");
    }

    static byte[] sha256(byte[] data) {
        try {
            return MessageDigest.getInstance("SHA-256").digest(data);
        } catch (NoSuchAlgorithmException e) {
            throw new IllegalStateException(e);
        }
    }
}
