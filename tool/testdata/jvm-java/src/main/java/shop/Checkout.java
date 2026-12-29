package shop;

import java.math.BigDecimal;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.function.Function;

public class Checkout {
    static final Map<String, Integer> STOCK;

    static {
        STOCK = Map.of("pen", 5, "ink", 0);
    }

    static class OutOfStock extends RuntimeException {
        final String sku;

        OutOfStock(String sku) {
            super(sku + " is gone");
            this.sku = sku;
        }
    }

    /** discount has a branch that doesn't run, and one line with two ways through. */
    static BigDecimal discount(BigDecimal total, boolean member) {
        if (!member) return BigDecimal.ZERO;
        BigDecimal rate;
        if (total.compareTo(new BigDecimal("100")) > 0) {
            // only for large orders
            rate = new BigDecimal("0.10");
        } else {
            rate = new BigDecimal("0.05");
        }
        return total.multiply(rate);
    }

    static BigDecimal total(List<Order.Line> lines) {
        BigDecimal sum = BigDecimal.ZERO;
        for (Order.Line line : lines) {
            if (line.count() > 3) {
                continue;
            }
            sum = sum.add(line.total());
        }
        for (int i = 0; i < 2; i++) {
            int twice = i * 2;
            sum = sum.add(BigDecimal.valueOf(twice));
        }
        int left = 2;
        while (left > 0) {
            left--;
        }
        return sum;
    }

    static void reserve(String sku) {
        Integer have = STOCK.get(sku);
        if (have == null || have == 0) {
            throw new OutOfStock(sku);
        }
    }

    /** reserveAll catches what one of the project's functions threw, and what the JDK did. */
    static int reserveAll(List<Order.Line> lines) {
        int failed = 0;
        for (Order.Line line : lines) {
            try {
                reserve(line.sku());
                failed += 0;
            } catch (OutOfStock e) {
                failed++;
            } finally {
                note(line.sku());
            }
        }
        try {
            Integer.parseInt("x");
            failed = 100;
        } catch (NumberFormatException e) {
            failed += 10;
        }
        return failed;
    }

    static void note(String text) {}

    static String kind(Object o) {
        return switch (o) {
            case Integer i when i > 3 -> "big";
            case Integer i -> "small";
            default -> {
                String s = o.toString();
                yield s;
            }
        };
    }

    static List<String> skus(Order order, String prefix) {
        return order.lines().stream()
            .filter(l -> l.count() > 0)
            .map(l -> {
                String s = prefix + l.sku();
                return s;
            })
            .toList();
    }

    static int parallel(Order order) throws Exception {
        try (ExecutorService pool = Executors.newFixedThreadPool(2)) {
            Future<Integer> a = pool.submit(() -> work(1));
            Future<Integer> b = pool.submit(() -> work(2));
            CompletableFuture<Integer> c = CompletableFuture.supplyAsync(() -> work(3))
                .thenApply(x -> work(x));
            int[] seen = new int[1];
            Thread t = new Thread(new Runnable() {
                @Override public void run() {
                    seen[0] = work(4);
                }
            });
            t.start();
            t.join();
            Thread v = Thread.startVirtualThread(() -> work(5));
            v.join();
            return a.get() + b.get() + c.get() + seen[0];
        }
    }

    static int work(int n) { return n * 10; }

    static <T, R> Optional<R> twice(T in, Function<T, R> f) {
        f.apply(in);
        return Optional.of(f.apply(in));
    }

    /** pay changes the order it was given. */
    static BigDecimal pay(Order order, boolean member) throws Exception {
        BigDecimal sum = total(order.lines());
        BigDecimal off = discount(sum, member);
        int failed = reserveAll(order.lines());
        List<String> skus = skus(order, "s-");
        int n = parallel(order);
        Optional<String> k = twice(n, Checkout::kind);
        order.pay();
        return sum.subtract(off);
    }
}
