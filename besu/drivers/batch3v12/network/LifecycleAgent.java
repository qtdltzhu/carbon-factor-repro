import java.nio.file.Files;
import java.nio.file.Path;

/** Private, file-signalled shutdown hook launcher; not a peer or RPC endpoint. */
public class LifecycleAgent {
    private static void exitNormally() {
        new Thread(() -> { try { Thread.sleep(200); } catch (InterruptedException ignored) {} System.exit(0); },
                   "batch3-normal-jvm-shutdown").start();
    }
    public static void agentmain(String signal) {
        if (!"batch3-exit".equals(signal)) throw new IllegalArgumentException("unexpected signal");
        exitNormally();
    }
    public static void premain(String path) {
        final Path stop = Path.of(path);
        Thread watch = new Thread(() -> {
            try {
                while (!Files.exists(stop)) Thread.sleep(1000);
                exitNormally();
            } catch (InterruptedException ex) { Thread.currentThread().interrupt(); }
        }, "batch3-private-stop-request");
        watch.setDaemon(true);
        watch.start();
    }
}
