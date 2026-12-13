package decktuner.harness;

import java.io.File;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;

import forge.GuiDesktop;
import forge.gui.GuiBase;
import forge.model.FModel;

/**
 * Boots Forge's card database without forge.view.Main (which starts Sentry
 * crash reporting). Forge resolves res/ against getAssetsDir(), so pointing
 * that at the install lets the harness run from any working directory.
 * Must run before any Forge class that reads ForgeConstants is loaded.
 */
final class ForgeBoot {
    private static boolean booted;

    private ForgeBoot() {}

    static synchronized void boot(File forgeDir) {
        if (booted) {
            return;
        }
        if (!new File(forgeDir, "res").isDirectory()) {
            throw new IllegalArgumentException("not a Forge install (no res/): " + forgeDir);
        }
        final String assets = forgeDir.getAbsolutePath() + File.separator;
        System.setProperty("java.awt.headless", "true");
        GuiBase.setInterface(new GuiDesktop() {
            @Override
            public String getAssetsDir() {
                return assets;
            }
        });
        FModel.initialize(null, null);
        booted = true;
    }

    /** First line of build.txt in the install, or "unknown". */
    static String build(File forgeDir) {
        try {
            final String text = Files.readString(new File(forgeDir, "build.txt").toPath(), StandardCharsets.UTF_8);
            final String line = text.strip().lines().findFirst().orElse("");
            return line.isEmpty() ? "unknown" : line;
        } catch (IOException e) {
            return "unknown";
        }
    }
}
