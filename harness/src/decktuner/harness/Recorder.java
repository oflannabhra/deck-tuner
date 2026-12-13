package decktuner.harness;

import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.HashMap;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Random;
import java.util.TreeSet;

import com.google.common.collect.Multimap;
import com.google.common.eventbus.Subscribe;
import com.google.gson.Gson;
import com.google.gson.GsonBuilder;

import forge.ai.ComputerUtilMana;
import forge.game.Game;
import forge.game.GameEntity;
import forge.game.GameEntityView;
import forge.game.card.Card;
import forge.game.card.CardView;
import forge.game.event.GameEventAttackersDeclared;
import forge.game.event.GameEventBlockersDeclared;
import forge.game.event.GameEventCardChangeZone;
import forge.game.event.GameEventCardCounters;
import forge.game.event.GameEventCardSacrificed;
import forge.game.event.GameEventGameStarted;
import forge.game.event.GameEventLandPlayed;
import forge.game.event.GameEventMulligan;
import forge.game.event.GameEventPlayerDamaged;
import forge.game.event.GameEventPlayerLivesChanged;
import forge.game.event.GameEventShuffle;
import forge.game.event.GameEventSpellAbilityCast;
import forge.game.event.GameEventSpellRemovedFromStack;
import forge.game.event.GameEventSpellResolved;
import forge.game.event.GameEventTurnBegan;
import forge.game.event.GameEventTurnPhase;
import forge.game.phase.PhaseType;
import forge.game.player.Player;
import forge.game.player.PlayerView;
import forge.game.spellability.SpellAbility;
import forge.game.spellability.SpellAbilityStackInstance;
import forge.game.spellability.TargetChoices;
import forge.game.zone.MagicStack;
import forge.game.zone.ZoneType;
import forge.item.IPaperCard;
import forge.util.MyRandom;

/**
 * Listens on one game's event bus and writes the schema-1 event records
 * (docs/events-jsonl.md) into a buffer. Forge posts events on the game
 * thread, so live Game state is read here directly. Also pins libraries and
 * reseeds at game start (docs/jobs-jsonl.md "Determinism").
 */
final class Recorder {
    /** A seat's deck as the game sees it. */
    record SeatDeck(int seat, DeckJson deck, String sha256, Map<String, List<Integer>> slotsByForgeName,
            List<String> commanderForgeNames) {}

    private static final Gson GSON = new GsonBuilder().serializeNulls().disableHtmlEscaping().create();

    private final Game game;
    private final Job job;
    private final List<SeatDeck> seats;
    private final Map<String, Object> engine;
    private final int turnCap;

    private final Refs refs = new Refs();
    private final StringBuilder buf = new StringBuilder(32 * 1024);
    private int lines;
    private boolean closed;
    private boolean started;
    private boolean capHit;
    private RuntimeException failure;
    private int lastTurn;

    private final Map<Integer, Integer> seatByPlayerId = new HashMap<>();
    private final List<Player> playersBySeat = new ArrayList<>();
    private final int[] mulligans = new int[5];
    private final int[] ownTurns = new int[5];
    private final boolean[] lost = new boolean[5];
    private final List<Integer> eliminated = new ArrayList<>();
    private final Map<Integer, String> spellsOnStack = new HashMap<>();
    private Map<String, Object> lastDamage;
    private String lastZoneRef;
    /** A library-to-hand move waiting for the engine's draw count to say whether it was a draw. */
    private Map<String, Object> pendingMove;
    private int pendingSeat;
    private int pendingDrawsBefore;

    Recorder(Game game, Job job, List<SeatDeck> seats, Map<String, Object> engine) {
        this.game = game;
        this.job = job;
        this.seats = seats;
        this.engine = engine;
        this.turnCap = 4 * job.turnLimitRounds();
    }

    boolean capHit() {
        return capHit;
    }

    /** The first exception a handler threw, or null. Forge's event bus would only log it. */
    synchronized RuntimeException failure() {
        return failure;
    }

    private void fail(RuntimeException ex) {
        if (failure == null) {
            failure = ex;
        }
    }

    int lastTurn() {
        return lastTurn;
    }

    // ------------------------------------------------------------ setup

    @Subscribe
    public synchronized void onStarted(GameEventGameStarted e) {
        try {
            onStartedBody(e);
        } catch (RuntimeException ex) {
            fail(ex);
        }
    }

    private void onStartedBody(GameEventGameStarted e) {
        if (closed) {
            return;
        }
        final List<Player> players = new ArrayList<>();
        for (Player p : game.getPlayers()) {
            players.add(p);
        }
        if (players.size() != 4) {
            throw new IllegalStateException("expected 4 players, got " + players.size());
        }
        final List<Map<String, Object>> seatRecs = new ArrayList<>();
        for (int i = 0; i < 4; i++) {
            final Player p = players.get(i);
            final SeatDeck sd = seats.get(i);
            seatByPlayerId.put(p.getId(), i + 1);
            playersBySeat.add(p);
            final List<Integer> order = pin(p, sd);
            bindCommanders(p, sd);
            final Map<String, Object> s = new LinkedHashMap<>();
            s.put("seat", i + 1);
            s.put("deck", sd.deck().name);
            s.put("deck_sha256", sd.sha256());
            final List<String> cmdrs = new ArrayList<>();
            for (DeckJson.Card c : sd.deck().commanders) {
                cmdrs.add(c.name());
            }
            s.put("commanders", cmdrs);
            s.put("library", order);
            seatRecs.add(s);
        }
        MyRandom.setRandom(new Random(Seeds.postSetup(job.seed())));

        final Map<String, Object> r = new LinkedHashMap<>();
        r.put("k", "game_start");
        r.put("schema_version", 1);
        r.put("job_id", job.jobId());
        r.put("seed", job.seed());
        r.put("turn_limit_rounds", job.turnLimitRounds());
        r.put("engine", engine);
        r.put("first_seat", seatOf(e.firstTurn()));
        r.put("seats", seatRecs);
        write(r);
        started = true;
    }

    /** Overwrites p's library with the seed's order; binds every library card to its slot ref. */
    private List<Integer> pin(Player p, SeatDeck sd) {
        final Map<String, List<Card>> byName = new HashMap<>();
        for (Card c : p.getCardsIn(ZoneType.Library)) {
            byName.computeIfAbsent(forgeName(c), k -> new ArrayList<>()).add(c);
        }
        final Map<Integer, Card> bySlot = new HashMap<>();
        for (Map.Entry<String, List<Card>> en : byName.entrySet()) {
            final List<Card> cs = en.getValue();
            cs.sort(Comparator.comparingInt(Card::getId));
            final List<Integer> slots = sd.slotsByForgeName().get(en.getKey());
            if (slots == null || slots.size() != cs.size()) {
                throw new IllegalStateException("seat " + sd.seat() + ": library has " + cs.size() + " x " + en.getKey()
                        + ", deck.json slots " + slots);
            }
            for (int i = 0; i < cs.size(); i++) {
                bySlot.put(slots.get(i), cs.get(i));
            }
        }
        if (bySlot.size() != sd.deck().cards.size()) {
            throw new IllegalStateException("seat " + sd.seat() + ": library has " + bySlot.size() + " cards, deck.json "
                    + sd.deck().cards.size());
        }
        final List<Integer> order = Seeds.libraryOrder(job.seed(), sd.seat(), new ArrayList<>(new TreeSet<>(bySlot.keySet())));
        final List<Card> lib = new ArrayList<>();
        for (int slot : order) {
            final Card c = bySlot.get(slot);
            lib.add(c);
            refs.bind(c.getId(), sd.seat() + "." + slot);
        }
        p.getZone(ZoneType.Library).setCards(lib);
        return order;
    }

    private void bindCommanders(Player p, SeatDeck sd) {
        final List<Card> cmdrs = new ArrayList<>(p.getCommanders());
        final List<String> want = sd.commanderForgeNames();
        for (int i = 0; i < want.size(); i++) {
            Card match = null;
            for (Card c : cmdrs) {
                if (forgeName(c).equals(want.get(i))) {
                    match = c;
                    break;
                }
            }
            if (match == null) {
                throw new IllegalStateException("seat " + sd.seat() + ": commander " + want.get(i) + " not in the command zone");
            }
            cmdrs.remove(match);
            refs.bind(match.getId(), sd.seat() + ".c" + (i + 1));
        }
    }

    private static String forgeName(Card c) {
        final IPaperCard pc = c.getPaperCard();
        return pc != null ? pc.getName() : c.getName();
    }

    @Subscribe
    public synchronized void onMulligan(GameEventMulligan e) {
        try {
            onMulliganBody(e);
        } catch (RuntimeException ex) {
            fail(ex);
        }
    }

    private void onMulliganBody(GameEventMulligan e) {
        if (closed || !started) {
            return;
        }
        flushPending();
        mulligans[seatOf(e.player())]++;
    }

    // ------------------------------------------------------------ turns

    @Subscribe
    public synchronized void onTurn(GameEventTurnBegan e) {
        try {
            onTurnBody(e);
        } catch (RuntimeException ex) {
            fail(ex);
        }
    }

    private void onTurnBody(GameEventTurnBegan e) {
        if (closed || !started) {
            return;
        }
        flushPending();
        if (e.turnNumber() > turnCap) {
            capHit = true;
            flushPending();
            closed = true;
            game.setGameOver(forge.game.GameEndReason.Draw);
            return;
        }
        lastTurn = e.turnNumber();
        if (e.turnNumber() == 1) {
            final Map<String, Object> o = new LinkedHashMap<>();
            o.put("k", "opening");
            o.put("t", 1);
            o.put("ph", "untap");
            final List<List<String>> hands = new ArrayList<>();
            for (Player p : playersBySeat) {
                hands.add(handRefs(p));
            }
            o.put("hands", hands);
            o.put("mulligans", List.of(mulligans[1], mulligans[2], mulligans[3], mulligans[4]));
            write(o);
        }
        final int seat = seatOf(e.turnOwner());
        ownTurns[seat]++;
        final Map<String, Object> r = new LinkedHashMap<>();
        r.put("k", "turn");
        r.put("t", e.turnNumber());
        r.put("ph", "untap");
        r.put("seat", seat);
        r.put("own", ownTurns[seat]);
        write(r);
        after();
    }

    @Subscribe
    public synchronized void onPhase(GameEventTurnPhase e) {
        try {
            onPhaseBody(e);
        } catch (RuntimeException ex) {
            fail(ex);
        }
    }

    private void onPhaseBody(GameEventTurnPhase e) {
        if (closed || !started) {
            return;
        }
        flushPending();
        if (e.phase() != PhaseType.MAIN1) {
            return;
        }
        final Player p = game.getPlayer(e.playerTurn());
        final int seat = seatOf(p);
        int lands = 0;
        int creatures = 0;
        int power = 0;
        for (Card c : p.getCardsIn(ZoneType.Battlefield)) {
            if (c.isLand()) {
                lands++;
            }
            if (c.isCreature()) {
                creatures++;
                power += c.getNetPower();
            }
        }
        final int mana = ComputerUtilMana.getAvailableManaEstimate(p);
        boolean castable = false;
        for (Card c : p.getCardsIn(ZoneType.Command)) {
            if (p.getCommanders().contains(c) && mana >= c.getCMC() + 2 * p.getCommanderCast(c)) {
                castable = true;
            }
        }
        final Map<String, Object> r = common("snap");
        r.put("seat", seat);
        r.put("lands", lands);
        r.put("mana", mana);
        r.put("hand", handRefs(p));
        r.put("lib", p.getCardsIn(ZoneType.Library).size());
        r.put("creatures", creatures);
        r.put("power", power);
        r.put("cmdr_castable", castable);
        r.put("life", lifeList());
        write(r);
        after();
    }

    // ------------------------------------------------------------ zones

    @Subscribe
    public synchronized void onZone(GameEventCardChangeZone e) {
        try {
            onZoneBody(e);
        } catch (RuntimeException ex) {
            fail(ex);
        }
    }

    private void onZoneBody(GameEventCardChangeZone e) {
        if (closed || !started) {
            return;
        }
        flushPending();
        final ZoneType from = e.from() == null ? null : e.from().zoneType();
        final ZoneType to = e.to() == null ? null : e.to().zoneType();
        if (from == ZoneType.Stack || to == ZoneType.Stack || game.getPhaseHandler().getTurn() == 0) {
            // Stack moves are cast/resolve; setup moves (opening hands, mulligans) are the opening record.
            after();
            return;
        }
        final CardView cv = e.card();
        final Card live = game.findByView(cv);
        final boolean token = cv.isToken();
        String ref = refs.known(cv.getId());
        if (ref == null && token && to == ZoneType.Battlefield) {
            ref = refs.fresh(cv.getId(), true);
            final Map<String, Object> r = common("token");
            r.put("seat", seatOf(cv.getController()));
            r.put("c", ref);
            r.put("name", cv.getName());
            r.put("types", live != null ? live.getType().toString().replaceFirst("^Token ", "") : "");
            putBy(r, resolvingRef());
            write(r);
            after();
            return;
        }
        if (ref == null) {
            ref = introduce(cv);
        }
        final Map<String, Object> r = common("zone");
        r.put("c", ref);
        r.put("from", Vocab.zone(from));
        r.put("to", Vocab.zone(to));
        putBy(r, resolvingRef());
        if (from == ZoneType.Library && to == ZoneType.Hand) {
            // The engine counts a draw only after posting the move: decide at the next event.
            final Player owner = game.getPlayer(cv.getOwner());
            pendingMove = r;
            pendingSeat = seatOf(owner);
            pendingDrawsBefore = owner.getNumDrawnThisTurn();
            return;
        }
        write(r);
        lastZoneRef = ref;
        after();
    }

    /** Writes the pending library-to-hand move as a draw or a zone record. */
    private void flushPending() {
        final Map<String, Object> m = pendingMove;
        if (m == null) {
            return;
        }
        pendingMove = null;
        final Player p = playersBySeat.get(pendingSeat - 1);
        final boolean drew = p.getNumDrawnThisTurn() > pendingDrawsBefore
                || (game.getPhaseHandler().getTurn() != (Integer) m.get("t") && p.getNumDrawnThisTurn() > 0);
        if (drew) {
            final Map<String, Object> r = new LinkedHashMap<>();
            r.put("k", "draw");
            r.put("t", m.get("t"));
            r.put("ph", m.get("ph"));
            r.put("seat", pendingSeat);
            r.put("c", m.get("c"));
            if (m.containsKey("by")) {
                r.put("by", m.get("by"));
            }
            write(r);
        } else {
            write(m);
            lastZoneRef = (String) m.get("c");
        }
        after();
    }

    private static void putBy(Map<String, Object> r, Object by) {
        if (by != null) {
            r.put("by", by);
        }
    }

    @Subscribe
    public synchronized void onLand(GameEventLandPlayed e) {
        try {
            onLandBody(e);
        } catch (RuntimeException ex) {
            fail(ex);
        }
    }

    private void onLandBody(GameEventLandPlayed e) {
        if (closed || !started) {
            return;
        }
        flushPending();
        final String ref = refOrIntroduce(e.land());
        // The engine posts the zone move before the land play: drop that record.
        if (ref.equals(lastZoneRef) && lastLineIsZoneTo(ref, "battlefield")) {
            dropLastLine();
        }
        final Map<String, Object> r = common("land");
        r.put("seat", seatOf(e.player()));
        r.put("c", ref);
        write(r);
        after();
    }

    @Subscribe
    public synchronized void onShuffle(GameEventShuffle e) {
        try {
            onShuffleBody(e);
        } catch (RuntimeException ex) {
            fail(ex);
        }
    }

    private void onShuffleBody(GameEventShuffle e) {
        if (closed || !started) {
            return;
        }
        flushPending();
        if (game.getPhaseHandler().getTurn() == 0) {
            return;
        }
        final Map<String, Object> r = common("shuffle");
        r.put("seat", seatOf(e.player()));
        putBy(r, resolvingRef());
        write(r);
        after();
    }

    // ------------------------------------------------------------ stack

    @Subscribe
    public synchronized void onCast(GameEventSpellAbilityCast e) {
        try {
            onCastBody(e);
        } catch (RuntimeException ex) {
            fail(ex);
        }
    }

    private void onCastBody(GameEventSpellAbilityCast e) {
        if (closed || !started) {
            return;
        }
        flushPending();
        final SpellAbility sa = liveSa(e.sa().getId());
        if (sa == null || sa.isManaAbility()) {
            after();
            return;
        }
        final Card host = sa.getHostCard();
        final String ref = host == null ? null : refOrIntroduce(host.getView());
        final int seat = seatOf(sa.getActivatingPlayer());
        final Map<String, Object> r;
        if (sa.isSpell()) {
            r = common("cast");
            r.put("seat", seat);
            r.put("c", ref);
            r.put("from", host == null || host.getCastFrom() == null ? "other" : Vocab.zone(host.getCastFrom().getZoneType()));
            r.put("mv", host == null ? 0 : host.getCMC());
            if (sa.getXManaCostPaid() != null) {
                r.put("x", sa.getXManaCostPaid());
            }
            final int paid = sa.getTotalManaSpent();
            r.put("paid", paid);
            if (sa.isCastFromPlayEffect() && paid == 0) {
                r.put("free", true);
            }
            if (sa.isCopied()) {
                r.put("copy", true);
            }
            spellsOnStack.put(sa.getId(), ref);
        } else if (sa.isTrigger() || sa.isWrapper()) {
            if (ref == null || !ref.contains(".c")) {
                // Only commanders' triggers: other engines show as `by` on what they make.
                after();
                return;
            }
            r = common("trigger");
            r.put("seat", seat);
            r.put("c", ref);
        } else {
            r = common("activate");
            r.put("seat", seat);
            r.put("c", ref);
            r.put("paid", sa.getTotalManaSpent());
        }
        addTargets(r, sa, seat);
        write(r);
        after();
    }

    private void addTargets(Map<String, Object> r, SpellAbility sa, int seat) {
        final List<Object> targets = new ArrayList<>();
        Integer cmdrOwner = null;
        for (TargetChoices tc : sa.getAllTargetChoices()) {
            if (tc == null) {
                continue;
            }
            for (GameEntity ent : tc.getTargetEntities()) {
                if (ent instanceof Player p) {
                    targets.add(seatOf(p));
                } else if (ent instanceof Card c) {
                    final String tref = refOrIntroduce(c.getView());
                    targets.add(tref);
                    if (tref.contains(".c")) {
                        final int owner = Integer.parseInt(tref.substring(0, tref.indexOf('.')));
                        if (owner != seat) {
                            cmdrOwner = owner;
                        }
                    }
                }
            }
        }
        if (!targets.isEmpty()) {
            r.put("targets", targets);
        }
        if (cmdrOwner != null) {
            r.put("cmdr_owner_hand", handRefs(playersBySeat.get(cmdrOwner - 1)));
        }
    }

    private SpellAbility liveSa(int id) {
        for (SpellAbilityStackInstance si : game.getStack()) {
            final SpellAbility sa = si.getSpellAbility();
            if (sa != null && sa.getId() == id) {
                return sa;
            }
        }
        return null;
    }

    @Subscribe
    public synchronized void onResolved(GameEventSpellResolved e) {
        try {
            onResolvedBody(e);
        } catch (RuntimeException ex) {
            fail(ex);
        }
    }

    private void onResolvedBody(GameEventSpellResolved e) {
        if (closed || !started) {
            return;
        }
        flushPending();
        final String ref = spellsOnStack.remove(e.spell().getId());
        if (ref != null && e.hasFizzled()) {
            final Map<String, Object> r = common("fizzled");
            r.put("c", ref);
            write(r);
        }
        after();
    }

    @Subscribe
    public synchronized void onRemoved(GameEventSpellRemovedFromStack e) {
        try {
            onRemovedBody(e);
        } catch (RuntimeException ex) {
            fail(ex);
        }
    }

    private void onRemovedBody(GameEventSpellRemovedFromStack e) {
        if (closed || !started) {
            return;
        }
        flushPending();
        // Posted on every removal. Forge posts SpellResolved (which drops the
        // spell from spellsOnStack) before it removes a resolved spell, so a
        // spell still tracked here left the stack without resolving.
        final String ref = spellsOnStack.remove(e.sa().getId());
        if (ref != null) {
            final Map<String, Object> r = common("countered");
            r.put("c", ref);
            write(r);
        }
        after();
    }

    // ------------------------------------------------------------ combat

    @Subscribe
    public synchronized void onAttack(GameEventAttackersDeclared e) {
        try {
            onAttackBody(e);
        } catch (RuntimeException ex) {
            fail(ex);
        }
    }

    private void onAttackBody(GameEventAttackersDeclared e) {
        if (closed || !started) {
            return;
        }
        flushPending();
        final List<List<Object>> pairs = new ArrayList<>();
        final Multimap<GameEntityView, CardView> m = e.attackersMap();
        for (Map.Entry<GameEntityView, CardView> en : m.entries()) {
            pairs.add(java.util.Arrays.asList(refOrIntroduce(en.getValue()), entity(en.getKey())));
        }
        if (!pairs.isEmpty()) {
            final Map<String, Object> r = common("attack");
            r.put("seat", seatOf(e.player()));
            r.put("attackers", pairs);
            write(r);
        }
        after();
    }

    @Subscribe
    public synchronized void onBlock(GameEventBlockersDeclared e) {
        try {
            onBlockBody(e);
        } catch (RuntimeException ex) {
            fail(ex);
        }
    }

    private void onBlockBody(GameEventBlockersDeclared e) {
        if (closed || !started) {
            return;
        }
        flushPending();
        final List<List<Object>> pairs = new ArrayList<>();
        for (Multimap<CardView, CardView> m : e.blockers().values()) {
            // Keyed by attacker, valued by its blockers.
            for (Map.Entry<CardView, CardView> en : m.entries()) {
                pairs.add(java.util.Arrays.asList(refOrIntroduce(en.getValue()), refOrIntroduce(en.getKey())));
            }
        }
        if (!pairs.isEmpty()) {
            final Map<String, Object> r = common("block");
            r.put("blocks", pairs);
            write(r);
        }
        after();
    }

    private Object entity(GameEntityView v) {
        if (v instanceof PlayerView pv) {
            return seatOf(pv);
        }
        if (v instanceof CardView cv) {
            return refOrIntroduce(cv);
        }
        return null;
    }

    // ------------------------------------------------------------ life and damage

    @Subscribe
    public synchronized void onDamage(GameEventPlayerDamaged e) {
        try {
            onDamageBody(e);
        } catch (RuntimeException ex) {
            fail(ex);
        }
    }

    private void onDamageBody(GameEventPlayerDamaged e) {
        if (closed || !started) {
            return;
        }
        flushPending();
        final Map<String, Object> r = common("damage");
        r.put("src", e.source() == null ? null : refOrIntroduce(e.source()));
        r.put("to", seatOf(e.target()));
        r.put("n", e.amount());
        r.put("combat", e.combat());
        write(r);
        lastDamage = r;
        after();
    }

    @Subscribe
    public synchronized void onLife(GameEventPlayerLivesChanged e) {
        try {
            onLifeBody(e);
        } catch (RuntimeException ex) {
            fail(ex);
        }
    }

    private void onLifeBody(GameEventPlayerLivesChanged e) {
        if (closed || !started) {
            return;
        }
        flushPending();
        final int seat = seatOf(e.player());
        final Map<String, Object> d = lastDamage;
        lastDamage = null;
        if (d != null && d.get("to").equals(seat) && d.get("n").equals(e.oldLives() - e.newLives())) {
            // The damage record just written explains this change.
            after();
            return;
        }
        final Object by = resolvingRef();
        final Map<String, Object> r = common("life");
        r.put("seat", seat);
        r.put("from", e.oldLives());
        r.put("to", e.newLives());
        putBy(r, by);
        write(r);
        after();
    }

    // ------------------------------------------------------------ permanents

    @Subscribe
    public synchronized void onCounters(GameEventCardCounters e) {
        try {
            onCountersBody(e);
        } catch (RuntimeException ex) {
            fail(ex);
        }
    }

    private void onCountersBody(GameEventCardCounters e) {
        if (closed || !started) {
            return;
        }
        flushPending();
        final Map<String, Object> r = common("counter");
        r.put("c", refOrIntroduce(e.card()));
        r.put("type", Vocab.counter(e.type()));
        r.put("from", e.oldValue());
        r.put("to", e.newValue());
        write(r);
        after();
    }

    @Subscribe
    public synchronized void onSacrifice(GameEventCardSacrificed e) {
        try {
            onSacrificeBody(e);
        } catch (RuntimeException ex) {
            fail(ex);
        }
    }

    private void onSacrificeBody(GameEventCardSacrificed e) {
        if (closed || !started) {
            return;
        }
        flushPending();
        final Map<String, Object> r = common("sacrifice");
        r.put("seat", seatOf(e.card().getController()));
        r.put("c", refOrIntroduce(e.card()));
        r.put("cost", !game.getStack().isResolving());
        write(r);
        after();
    }

    // ------------------------------------------------------------ end

    /** Runs after every handled event: records players who have just lost. */
    private void after() {
        for (int seat = 1; seat <= 4; seat++) {
            final Player p = playersBySeat.get(seat - 1);
            if (!lost[seat] && p.hasLost()) {
                lost[seat] = true;
                eliminated.add(seat);
                final Map<String, Object> r = common("lose");
                r.put("seat", seat);
                r.put("reason", Vocab.loss(p.getOutcome() == null ? null : p.getOutcome().lossState));
                write(r);
            }
        }
    }

    /**
     * Closes the game: writes game_end and returns the result fields.
     * endReason is win, draw, turn_cap or stopped.
     */
    synchronized Map<String, Object> finish(String endReason, Integer winner) {
        if (!started) {
            throw new IllegalStateException("game never started");
        }
        if (!closed && !"stopped".equals(endReason)) {
            flushPending();
            after();
        } else if (pendingMove != null) {
            flushPending();
        }
        closed = true;
        final List<Integer> places = new ArrayList<>();
        if (winner != null) {
            places.add(winner);
        }
        for (int seat = 1; seat <= 4; seat++) {
            if (!places.contains(seat) && !eliminated.contains(seat)) {
                places.add(seat);
            }
        }
        for (int i = eliminated.size() - 1; i >= 0; i--) {
            if (!places.contains(eliminated.get(i))) {
                places.add(eliminated.get(i));
            }
        }
        final Map<String, Object> r = new LinkedHashMap<>();
        r.put("k", "game_end");
        r.put("t", lastTurn);
        r.put("end_reason", endReason);
        r.put("winner", winner);
        r.put("places", places);
        r.put("rounds", (lastTurn + 3) / 4);
        write(r);
        return r;
    }

    byte[] bytes() {
        return buf.toString().getBytes(StandardCharsets.UTF_8);
    }

    /** The lines after game_start: what the event hash covers (game_start names the job). */
    byte[] playBytes() {
        final int nl = buf.indexOf("\n");
        return buf.substring(nl + 1).getBytes(StandardCharsets.UTF_8);
    }

    int lineCount() {
        return lines;
    }

    boolean started() {
        return started;
    }

    /** The seat whose outcome is a win, or null. */
    synchronized Integer winnerSeat() {
        for (int seat = 1; seat <= 4; seat++) {
            final Player p = playersBySeat.get(seat - 1);
            if (p.getOutcome() != null && p.getOutcome().hasWon()) {
                return seat;
            }
        }
        return null;
    }

    // ------------------------------------------------------------ helpers

    private Map<String, Object> common(String kind) {
        final Map<String, Object> r = new LinkedHashMap<>();
        r.put("k", kind);
        r.put("t", game.getPhaseHandler().getTurn());
        r.put("ph", Vocab.phase(game.getPhaseHandler().getPhase()));
        return r;
    }

    private void write(Map<String, Object> r) {
        buf.append(GSON.toJson(r)).append('\n');
        lines++;
        lastDamage = null;
    }

    private int lastLineStart() {
        final int end = buf.length() - 1;
        final int nl = buf.lastIndexOf("\n", end - 1);
        return nl + 1;
    }

    private boolean lastLineIsZoneTo(String ref, String to) {
        final String last = buf.substring(lastLineStart());
        return last.startsWith("{\"k\":\"zone\"") && last.contains("\"c\":\"" + ref + "\"")
                && last.contains("\"to\":\"" + to + "\"");
    }

    private void dropLastLine() {
        buf.setLength(lastLineStart());
        lines--;
        lastZoneRef = null;
    }

    private String refOrIntroduce(CardView cv) {
        final String ref = refs.known(cv.getId());
        return ref != null ? ref : introduce(cv);
    }

    /** Binds a t or x ref and writes the `card` record that introduces it. */
    private String introduce(CardView cv) {
        final String ref = refs.fresh(cv.getId(), cv.isToken());
        final Map<String, Object> r = common("card");
        r.put("c", ref);
        r.put("seat", seatOf(cv.getOwner()));
        r.put("name", cv.getName());
        write(r);
        return ref;
    }

    /** Ref of the card whose spell or ability is resolving now, or null. */
    private String resolvingRef() {
        final MagicStack stack = game.getStack();
        // isResolving stays true while Forge removes the finished item, so the stack can be empty.
        if (!stack.isResolving() || stack.isEmpty()) {
            return null;
        }
        final SpellAbility sa = stack.peekAbility();
        if (sa == null || sa.getHostCard() == null) {
            return null;
        }
        return refOrIntroduce(sa.getHostCard().getView());
    }

    private List<String> handRefs(Player p) {
        final List<String> out = new ArrayList<>();
        for (Card c : p.getCardsIn(ZoneType.Hand)) {
            out.add(refOrIntroduce(c.getView()));
        }
        return Refs.sorted(out);
    }

    private List<Integer> lifeList() {
        final List<Integer> out = new ArrayList<>();
        for (int seat = 1; seat <= 4; seat++) {
            final Player p = playersBySeat.get(seat - 1);
            out.add(lost[seat] || p.hasLost() ? null : p.getLife());
        }
        return out;
    }

    private int seatOf(Player p) {
        final Integer s = p == null ? null : seatByPlayerId.get(p.getId());
        if (s == null) {
            throw new IllegalStateException("unknown player " + p);
        }
        return s;
    }

    private int seatOf(PlayerView pv) {
        return seatOf(game.getPlayer(pv));
    }
}
