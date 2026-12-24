package com.acme.shop;

import java.util.List;
import com.acme.shop.pricing.PriceRule;
import com.acme.shop.pricing.*;

/* An order. The text "class Fake {" in this comment is not a type. */
public class Order extends BaseEntity<Long> implements Priced, java.io.Serializable {
    private final List<Item> items;

    public Order(List<Item> items) {
        this.items = items; // a call(x) in a comment is not a call
    }

    @Override
    public long total() {
        return PriceRule.apply(subtotal()) + this.tax() + items.size();
    }

    long subtotal() {
        String s = "not a method() {";
        return 0L;
    }

    private long tax() { return 0L; }

    static class Item {
        int qty() { return 1; }
    }
}
