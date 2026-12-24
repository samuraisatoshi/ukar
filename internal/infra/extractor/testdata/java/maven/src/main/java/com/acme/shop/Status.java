package com.acme.shop;

public enum Status implements Priced {
    OPEN,
    CLOSED;

    public long total() {
        return 0L;
    }
}
