package codetrace.jvm;

import java.lang.instrument.ClassFileTransformer;
import java.lang.instrument.Instrumentation;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.security.ProtectionDomain;
import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.regex.Pattern;

/** Boot reads the options that codetrace wrote and installs the transformers. */
public final class Boot {
    static volatile ClassLoader loader; // of the project's classes

    public static void start(String options, Instrumentation inst) throws Exception {
        Map<String, String> o = new HashMap<>();
        List<String> files = new ArrayList<>();
        for (String l : Files.readAllLines(Paths.get(options), StandardCharsets.UTF_8)) {
            int i = l.indexOf('=');
            if (l.indexOf('\t') >= 0) files.add(l);
            else if (i > 0) o.put(l.substring(0, i), l.substring(i + 1));
        }
        Path dir = Paths.get(o.get("dir"));
        Rt.out = Paths.get(o.get("out"));
        if (!o.getOrDefault("redact", "").isEmpty()) Rt.redact = Pattern.compile(o.get("redact"));
        Rt.CALLS = Integer.parseInt(o.get("calls"));
        int most = Integer.parseInt(o.getOrDefault("objects", "0"));
        if (most > 0) Things.most = most;
        Index index = new Index(dir, files);
        Weaver weaver = new Weaver(index);
        Rt.program = () -> new Program(index, weaver).write();

        Module base = Object.class.getModule(), us = Boot.class.getModule();
        Map<String, Set<Module>> open = new HashMap<>();
        for (String p : base.getPackages()) open.put(p, Collections.singleton(us));
        inst.redefineModule(base, Collections.singleton(us), Collections.emptyMap(), open, Collections.emptySet(), Collections.emptyMap());

        // Load what the transformers need before they are asked about it.
        Dump.text(new ArrayList<>(List.of("a", 1, Map.of("b", 2))));
        inst.addTransformer(new ClassFileTransformer() {
            @Override public byte[] transform(ClassLoader l, String name, Class<?> was, ProtectionDomain pd, byte[] bytes) {
                if (name == null || name.startsWith("codetrace/jvm/")) return null;
                try {
                    if (l == null) return Jdk.wants(name) ? Jdk.weave(name, bytes) : null;
                    if (l == ClassLoader.getPlatformClassLoader() || was != null || !index.ours(name)) return null;
                    byte[] b = weaver.weave(bytes);
                    if (b != null) loader = l;
                    return b;
                } catch (Throwable t) {
                    weaver.skipped.add(name.replace('/', '.') + ": " + t);
                    try { weaver.leave(bytes); } catch (Throwable x) { /* JaCoCo will differ */ }
                    if (System.getenv("CODETRACE_DEBUG") != null) t.printStackTrace();
                    return null;
                }
            }
        }, true);
        for (Class<?> c : inst.getAllLoadedClasses()) if (c.getClassLoader() == null && Jdk.wants(c.getName()) && inst.isModifiableClass(c)) {
            try { inst.retransformClasses(c); } catch (Throwable t) { System.err.println("codetrace: " + c.getName() + " can't be followed: " + t); }
        }
        Runtime.getRuntime().addShutdownHook(new Thread(Rt::finish, "codetrace"));
        Files.write(Rt.out.resolve(Rt.name() + ".pid"), new byte[0]);
        Rt.on = true;
    }
}
