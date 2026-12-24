package com.acme.shop;

public record Money(long cents) implements Priced {
    public long total() {
        return cents;
    }
}
