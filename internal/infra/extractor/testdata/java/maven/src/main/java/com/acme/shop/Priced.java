package com.acme.shop;

public interface Priced extends Comparable<Priced> {
    long total();
}
