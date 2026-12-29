package shop;

import java.math.BigDecimal;
import java.util.ArrayList;
import java.util.List;
import java.util.UUID;

/** Order prints itself, which a recording must never let it do. */
public class Order {
    public enum State { OPEN, PAID;
        boolean open() { return this == OPEN; }
    }

    public record Line(String sku, int count, BigDecimal price) {
        public Line {
            if (count < 1) throw new IllegalArgumentException("count " + count);
        }
        BigDecimal total() { return price.multiply(BigDecimal.valueOf(count)); }
    }

    static int printed;
    private final UUID id;
    private final List<Line> lines = new ArrayList<>();
    private final String cardToken;
    private State state = State.OPEN;
    private Order self = this;

    public Order(UUID id, String cardToken) {
        this.id = id;
        this.cardToken = cardToken;
    }

    public Order add(Line line) {
        lines.add(line);
        return this;
    }

    public Order add(String sku, int count, String price) {
        return add(new Line(sku, count, new BigDecimal(price)));
    }

    public List<Line> lines() { return lines; }

    void pay() { state = State.PAID; }

    boolean open() { return state.open(); }

    @Override public String toString() {
        printed++;
        return "Order " + id;
    }

    @Override public int hashCode() {
        printed++;
        return id.hashCode();
    }
}
