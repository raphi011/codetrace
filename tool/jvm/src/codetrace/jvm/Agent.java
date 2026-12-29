package codetrace.jvm;

import java.io.File;
import java.lang.instrument.Instrumentation;
import java.util.jar.JarFile;

/** Agent only puts the jar into the boot class path. The rest is loaded from there. */
public final class Agent {
    public static void premain(String options, Instrumentation inst) throws Exception {
        inst.appendToBootstrapClassLoaderSearch(new JarFile(new File(Agent.class.getProtectionDomain().getCodeSource().getLocation().toURI())));
        Class.forName("codetrace.jvm.Boot", true, null).getMethod("start", String.class, Instrumentation.class).invoke(null, options, inst);
    }
}
