import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.Map;
import java.util.TreeMap;
import java.util.stream.Collectors;
import java.util.stream.Stream;
import java.util.zip.CRC32;
import java.util.zip.ZipEntry;
import java.util.zip.ZipInputStream;
import java.util.zip.ZipOutputStream;

import javax.tools.JavaCompiler;
import javax.tools.ToolProvider;

import org.objectweb.asm.ClassReader;
import org.objectweb.asm.ClassWriter;
import org.objectweb.asm.commons.ClassRemapper;
import org.objectweb.asm.commons.Remapper;

/** Build makes agent.jar: the agent with ASM moved to a package of its own. The same source and JDK give the same bytes. */
public class Build {
    public static void main(String[] a) throws Exception {
        Path src = Paths.get(a[0]), out = Paths.get(a[1]), tmp = Files.createTempDirectory("agent");
        List<Path> sources;
        try (Stream<Path> s = Files.walk(src)) { sources = s.filter(p -> p.toString().endsWith(".java")).sorted().collect(Collectors.toList()); }
        List<String> args = new ArrayList<>(Arrays.asList("--release", "11", "-g:source,lines", "-Xlint:all,-options,-processing", "-proc:none", "-encoding", "UTF-8", "-cp", a[2] + java.io.File.pathSeparator + a[3], "-d", tmp.toString()));
        for (Path p : sources) args.add(p.toString());
        JavaCompiler c = ToolProvider.getSystemJavaCompiler();
        if (c.run(null, null, null, args.toArray(new String[0])) != 0) System.exit(1);

        Map<String, byte[]> in = new TreeMap<>(), jar = new TreeMap<>();
        try (Stream<Path> s = Files.walk(tmp)) { for (Path p : s.filter(Files::isRegularFile).collect(Collectors.toList())) in.put(tmp.relativize(p).toString().replace('\\', '/'), Files.readAllBytes(p)); }
        for (int i = 2; i < 4; i++) try (ZipInputStream z = new ZipInputStream(Files.newInputStream(Paths.get(a[i])))) {
            for (ZipEntry e; (e = z.getNextEntry()) != null; ) if (e.getName().endsWith(".class") && !e.getName().equals("module-info.class")) in.put(e.getName(), z.readAllBytes());
        }
        Remapper m = new Remapper(org.objectweb.asm.Opcodes.ASM9) {
            @Override public String map(String n) { return n.startsWith("org/objectweb/asm/") ? "codetrace/jvm/asm/" + n.substring(18) : n; }
        };
        for (Map.Entry<String, byte[]> e : in.entrySet()) {
            ClassWriter w = new ClassWriter(0);
            new ClassReader(e.getValue()).accept(new ClassRemapper(w, m), 0);
            jar.put(m.map(e.getKey().replace(".class", "")) + ".class", w.toByteArray());
        }
        jar.put("LICENSE-ASM.txt", Files.readAllBytes(src.resolveSibling("LICENSE-ASM.txt")));
        jar.put("source.sha256", digest(src, sources).getBytes(StandardCharsets.US_ASCII));
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        try (ZipOutputStream z = new ZipOutputStream(bytes)) {
            z.setLevel(9);
            put(z, "META-INF/MANIFEST.MF", ("Manifest-Version: 1.0\r\nPremain-Class: codetrace.jvm.Agent\r\nCan-Redefine-Classes: true\r\nCan-Retransform-Classes: true\r\n\r\n").getBytes(StandardCharsets.UTF_8));
            for (Map.Entry<String, byte[]> e : jar.entrySet()) put(z, e.getKey(), e.getValue());
        }
        Files.write(out, bytes.toByteArray());
        System.out.println(out + ": " + bytes.size() + " bytes");
    }

    static void put(ZipOutputStream z, String name, byte[] b) throws IOException {
        ZipEntry e = new ZipEntry(name);
        e.setTimeLocal(java.time.LocalDateTime.of(2000, 1, 1, 0, 0));
        z.putNextEntry(e);
        z.write(b);
    }

    /** digest is what TestAgentJar compares: the names and contents of the sources. */
    static String digest(Path src, List<Path> sources) throws Exception {
        MessageDigest d = MessageDigest.getInstance("SHA-256");
        for (Path p : sources) {
            d.update((src.relativize(p).toString().replace('\\', '/') + "\n").getBytes(StandardCharsets.UTF_8));
            d.update(Files.readAllBytes(p));
        }
        StringBuilder s = new StringBuilder();
        for (byte b : d.digest()) s.append(String.format("%02x", b));
        return s.toString();
    }
}
