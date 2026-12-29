package codetrace.jvm;

import org.objectweb.asm.ClassReader;
import org.objectweb.asm.ClassVisitor;
import org.objectweb.asm.ClassWriter;
import org.objectweb.asm.MethodVisitor;
import org.objectweb.asm.Opcodes;

/** Jdk adds to the JDK's classes where tasks are handed to other threads. */
final class Jdk implements Opcodes {
    static final String[] CLASSES = {"java.lang.Thread", "java.lang.VirtualThread", "java.lang.ThreadBuilders$BoundVirtualThread", "java.lang.Runtime",
        "java.util.concurrent.ThreadPoolExecutor", "java.util.concurrent.ScheduledThreadPoolExecutor", "java.util.concurrent.ForkJoinTask", "java.util.concurrent.ForkJoinPool"};
    static final String FUTURE = "java/util/concurrent/CompletableFuture$";

    static boolean wants(String c) {
        for (String x : CLASSES) if (x.equals(c.replace('/', '.'))) return true;
        return c.startsWith(FUTURE);
    }

    static byte[] weave(String cls, byte[] bytes) {
        ClassReader r = new ClassReader(bytes);
        ClassWriter w = new ClassWriter(r, ClassWriter.COMPUTE_MAXS);
        boolean[] changed = {false};
        r.accept(new ClassVisitor(ASM9, w) {
            @Override public MethodVisitor visitMethod(int access, String name, String desc, String sig, String[] ex) {
                MethodVisitor v = super.visitMethod(access, name, desc, sig, ex);
                String start = null, ret = null, run = null;
                int arg = 0;
                if (cls.equals("java/lang/Runtime")) { if (name.equals("halt")) start = "finish"; }
                else if (cls.startsWith("java/lang/")) { if (name.equals("start")) start = "spawn"; }
                else if (cls.endsWith("ThreadPoolExecutor")) {
                    if (name.equals("execute") && !cls.contains("Scheduled") || name.equals("delayedExecute")) { start = "spawn"; arg = 1; }
                    if (name.equals("runWorker")) run = "next";
                } else if (cls.endsWith("ForkJoinTask")) {
                    if (name.equals("<init>")) ret = "made";
                    if (name.equals("fork")) start = "spawn";
                    if (name.equals("doExec")) { start = "begin"; ret = "end"; }
                } else if (cls.endsWith("ForkJoinPool")) {
                    if ((access & ACC_PUBLIC) != 0 && (name.equals("invoke") || name.equals("submit") || name.equals("lazySubmit") || name.equals("execute")) && desc.startsWith("(Ljava/util/concurrent/ForkJoinTask;)")) { start = "spawn"; arg = 1; }
                } else if (name.equals("tryFire")) { start = "begin"; ret = "end"; }
                if (start == null && ret == null && run == null || (access & (ACC_ABSTRACT | ACC_NATIVE)) != 0) return v;
                changed[0] = true;
                final String s = start, e = ret, t = run;
                final int a = arg;
                return new MethodVisitor(ASM9, v) {
                    @Override public void visitCode() { super.visitCode(); if (s != null) call(s, a); }
                    void call(String n, int k) {
                        boolean none = n.equals("end") || n.equals("finish");
                        if (!none) super.visitVarInsn(ALOAD, k);
                        super.visitMethodInsn(INVOKESTATIC, Weaver.RT, n, none ? "()V" : "(Ljava/lang/Object;)V", false);
                    }
                    @Override public void visitInsn(int op) { if (e != null && op >= IRETURN && op <= RETURN) call(e, 0); super.visitInsn(op); }
                    @Override public void visitMethodInsn(int op, String o, String n, String d, boolean i) {
                        if (t != null && op == INVOKEINTERFACE && o.equals("java/lang/Runnable") && n.equals("run")) {
                            super.visitInsn(DUP);
                            super.visitMethodInsn(INVOKESTATIC, Weaver.RT, t, "(Ljava/lang/Object;)V", false);
                        }
                        super.visitMethodInsn(op, o, n, d, i);
                    }
                };
            }
        }, 0);
        return changed[0] ? w.toByteArray() : null;
    }
}
