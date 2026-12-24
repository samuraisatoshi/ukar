package deploy

import (
	"errors"
	"testing"
)

func TestParsePromotionLadder(t *testing.T) {
	// vazio = default completo
	lad, err := ParsePromotionLadder("")
	if err != nil || len(lad) != 4 || lad[0] != EnvDev || lad[3] != EnvProd {
		t.Fatalf("default = %v err=%v", lad, err)
	}
	// corredor reduzido (acme-api)
	lad, err = ParsePromotionLadder("dev, prod")
	if err != nil || len(lad) != 2 || lad[0] != EnvDev || lad[1] != EnvProd {
		t.Fatalf("dev,prod = %v err=%v", lad, err)
	}
	// env desconhecido = erro nominal
	if _, err = ParsePromotionLadder("dev,homolog"); err == nil {
		t.Fatal("env desconhecido deve falhar")
	}
	// duplicado = erro
	if _, err = ParsePromotionLadder("dev,dev"); err == nil {
		t.Fatal("duplicado deve falhar")
	}
}

func TestPromotionLadderNext(t *testing.T) {
	lad, _ := ParsePromotionLadder("dev,prod")
	next, err := lad.Next(EnvDev)
	if err != nil || next != EnvProd {
		t.Fatalf("Next(dev) = %s err=%v, want prod", next, err)
	}
	if _, err = lad.Next(EnvProd); !errors.Is(err, ErrLadderEnd) {
		t.Fatalf("Next(prod) = %v, want ErrLadderEnd", err)
	}
	if _, err = lad.Next(EnvStaging); !errors.Is(err, ErrEnvOutsideLadder) {
		t.Fatalf("Next(staging) fora do corredor = %v, want ErrEnvOutsideLadder", err)
	}
}

func TestPromotionLadderFilter(t *testing.T) {
	lad, _ := ParsePromotionLadder("dev,prod")
	ms := []Manifest{
		{Service: "api", Env: EnvDev}, {Service: "api", Env: EnvQA},
		{Service: "api", Env: EnvStaging}, {Service: "api", Env: EnvProd},
	}
	got := lad.Filter(ms)
	if len(got) != 2 || got[0].Env != EnvDev || got[1].Env != EnvProd {
		t.Fatalf("Filter = %v, want dev+prod", got)
	}
}

// Parity + ladder: key presente só em env FORA do corredor não é peer.
func TestParityScopedByLadder(t *testing.T) {
	lad, _ := ParsePromotionLadder("dev,prod")
	ms := []Manifest{
		{Service: "api", Env: EnvDev, EnvVars: []EnvVar{{Key: "A", Value: "1"}}},
		{Service: "api", Env: EnvProd, EnvVars: []EnvVar{{Key: "A", Value: "1"}}},
		{Service: "api", Env: EnvQA, EnvVars: []EnvVar{{Key: "A", Value: "1"}, {Key: "QA_ONLY", Value: "x"}}},
	}
	if rep := CheckKeyParity(lad.Filter(ms)); !rep.Ok {
		t.Fatalf("QA_ONLY fora do corredor não pode acusar parity: %+v", rep.Violations)
	}
	// sem o filtro, acusa (sanidade do teste)
	if rep := CheckKeyParity(ms); rep.Ok {
		t.Fatal("sanidade: sem filtro deveria acusar QA_ONLY")
	}
}
