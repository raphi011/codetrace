package shop;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertThrows;

import java.math.BigDecimal;
import java.util.UUID;

import org.junit.jupiter.api.Test;

class CheckoutTest {
    @Test
    void pays() throws Exception {
        Order order = new Order(UUID.fromString("01020000-0000-0000-0000-0000000000ff"), "tok-123")
            .add("pen", 2, "3.50")
            .add("ink", 1, "10.00")
            .add("cap", 4, "1.00");
        assertThrows(IllegalArgumentException.class, () -> order.add("pen", 0, "1"));
        BigDecimal paid = Checkout.pay(order, true);
        assertEquals(new BigDecimal("18.0500"), paid);
        assertFalse(order.open());
        assertEquals(0, Order.printed);
    }

    @Test
    void other() {
        assertEquals("small", Checkout.kind(1));
    }

    @Test
    void fails() {
        Checkout.reserve("ink");
    }
}
