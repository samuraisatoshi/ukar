package agentregistry

import (
	"strings"
	"testing"
)

func TestCompactWire_RoundTripAndEscaping(t *testing.T) {
	in := CompactMessage{
		CompactStamp: CompactStamp{
			WorkspaceID: "ws-alpha",
			MessageID:   "msg-42",
			FromAlias:   "deploy-bot",
			Verified:    false,
		},
		CompactBody: CompactBody{
			Type:     CompactBlock,
			Ref:      "CD-105",
			Evidence: "rg 'a|b' exited 1\nline2=val\tcol2\\end\r\nlast",
			Blocker:  "PORT=8080 missing | check env",
			Next:     "owner sets env and pings ready",
		},
	}
	line, err := EncodeCompactWire(in)
	if err != nil {
		t.Fatalf("encode failed: %v", err)
	}
	if strings.ContainsAny(line, "\r\n") {
		t.Fatalf("encoded line contains raw newline: %q", line)
	}
	if gotCols := len(strings.Split(line, "\t")); gotCols != CompactWireColumns {
		t.Fatalf("expected %d tab columns, got %d: %q", CompactWireColumns, gotCols, line)
	}
	out, err := DecodeCompactWire(line)
	if err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if out != in {
		t.Fatalf("round-trip mismatch:\ngot:  %+v\nwant: %+v", out, in)
	}
}

func TestCompactWire_RejectsMalformedAndForgedInputs(t *testing.T) {
	cases := []struct {
		name string
		line string
	}{
		{"wrong prefix", "RLP/1\tACK\tws\tid\tbot\t0\tref\tev\tblk\tnext"},
		{"wrong col count", "UAP/1\tACK\tws\tid\tbot\t0\tref"},
		{"invalid type", "UAP/1\tMERGE\tws\tid\tbot\t0\tref\tev\tblk\tnext"},
		{"invalid verified flag", "UAP/1\tACK\tws\tid\tbot\tyes\tref\tev\tblk\tnext"},
		{"raw newline", "UAP/1\tACK\tws\tid\tbot\t0\tref\tev\nbreak\tblk\tnext"},
		{"empty ws", "UAP/1\tACK\t\tid\tbot\t0\tref\tev\tblk\tnext"},
		{"empty from", "UAP/1\tACK\tws\tid\t\t0\tref\tev\tblk\tnext"},
		{"dangling escape", "UAP/1\tACK\tws\tid\tbot\t0\tref\tev\\\tblk\tnext"},
		{"unknown escape", "UAP/1\tACK\tws\tid\tbot\t0\tref\tev\\x\tblk\tnext"},
	}
	for _, tc := range cases {
		if _, err := DecodeCompactWire(tc.line); err == nil {
			t.Errorf("%s: expected error for %q", tc.name, tc.line)
		}
	}

	if _, err := EncodeCompactWire(CompactMessage{CompactBody: CompactBody{Type: CompactACK}, CompactStamp: CompactStamp{FromAlias: "bot"}}); err == nil {
		t.Fatal("expected error encoding empty workspace_id")
	}
	if _, err := EncodeCompactWire(CompactMessage{CompactBody: CompactBody{Type: "BOGUS"}, CompactStamp: CompactStamp{WorkspaceID: "ws", FromAlias: "bot"}}); err == nil {
		t.Fatal("expected error encoding invalid type")
	}
}
