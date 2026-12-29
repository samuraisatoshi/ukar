package main

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestEffectiveIndexPoolFallbackAndSplit(t *testing.T) {
	control := &pgxpool.Pool{}
	index := &pgxpool.Pool{}

	single := coreDeps{pool: control}
	if single.effectiveIndexPool() != control {
		t.Fatal("single-pool mode must fall back to deps.pool")
	}

	split := coreDeps{pool: control, indexPool: index}
	if split.effectiveIndexPool() != index {
		t.Fatal("split DB mode must return deps.indexPool")
	}
	if split.effectiveIndexPool() == control {
		t.Fatal("split DB mode must isolate indexPool from control pool")
	}
}
