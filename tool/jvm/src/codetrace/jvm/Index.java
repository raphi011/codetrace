package codetrace.jvm;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.TreeMap;
import java.util.TreeSet;

/** Index knows the source files of the project, as codetrace found them. */
final class Index {
    final Path dir;
    private final Map<String, List<String>> files = new HashMap<>(); // package/File.kt to paths
    private final Set<String> packages = new HashSet<>();
    private final Map<String, Source> sources = new HashMap<>();
    final Map<String, Set<Integer>> left = new TreeMap<>(); // lines of code that isn't recorded: what compilers add, initializers of fields
    final Map<String, String> all = new HashMap<>();

    Index(Path dir, List<String> lines) {
        this.dir = dir;
        for (String l : lines) {
            String[] p = l.split("\t", 2);
            String pkg = p[1].replace('.', '/'), name = p[0].substring(p[0].lastIndexOf('/') + 1);
            files.computeIfAbsent(pkg + "/" + name, k -> new ArrayList<>()).add(p[0]);
            packages.add(pkg);
            all.put(p[0], pkg);
        }
    }

    boolean ours(String cls) { int i = cls.lastIndexOf('/'); return packages.contains(i < 0 ? "" : cls.substring(0, i)); }

    /** find is the file a class was compiled from, or null for a library's. */
    String find(String cls, String file) {
        int i = cls.lastIndexOf('/');
        List<String> l = files.get((i < 0 ? "" : cls.substring(0, i)) + "/" + file);
        if (l == null) return null;
        if (l.size() == 1) return l.get(0);
        String top = cls.substring(i + 1);
        if (top.indexOf('$') > 0) top = top.substring(0, top.indexOf('$'));
        for (String f : l) for (Source.Type t : source(f).types) if (t.name.equals(top)) return f; // the same name in two modules
        return l.get(0);
    }

    Source source(String file) {
        return sources.computeIfAbsent(file, f -> {
            try {
                Source s = new Source(new String(Files.readAllBytes(dir.resolve(f)), StandardCharsets.UTF_8), !f.endsWith(".java"));
                // An inline function's lines run in its callers, which JaCoCo sees and we don't.
                for (Source.Decl d : s.decls) if (d.inline) for (int l = d.line; l <= d.last; l++) leaveOut(f, Collections.singleton(l));
                return s;
            }
            catch (IOException e) { return new Source("", false); }
        });
    }

    void leaveOut(String file, Set<Integer> lines) { left.computeIfAbsent(file, k -> new TreeSet<>()).addAll(lines); }
}
