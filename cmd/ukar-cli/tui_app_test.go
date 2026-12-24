package main

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

func tuiTestModel() tuiModel {
	m := tuiModel{sty: newStyler(TUIInfo{Mode: ModePlain})}
	m.runbooks = []runbook.Runbook{{ID: "a", Title: "A"}, {ID: "b", Title: "B"}}
	return m
}

func runeKey(r rune) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}} }

func TestTUI_Navigation(t *testing.T) {
	m2, _ := tuiTestModel().handleKey(runeKey('j'))
	if m2.(tuiModel).cursor != 1 {
		t.Errorf("j deve mover o cursor para 1, got %d", m2.(tuiModel).cursor)
	}
	// cursor não passa do fim
	m3 := m2.(tuiModel)
	m4, _ := m3.handleKey(runeKey('j'))
	if m4.(tuiModel).cursor != 1 {
		t.Errorf("j no fim deve manter cursor em 1, got %d", m4.(tuiModel).cursor)
	}
	// k volta
	m5, _ := m4.(tuiModel).handleKey(runeKey('k'))
	if m5.(tuiModel).cursor != 0 {
		t.Errorf("k deve voltar para 0, got %d", m5.(tuiModel).cursor)
	}
}

func TestTUI_RunEditQuitActions(t *testing.T) {
	mr, cmd := tuiTestModel().handleKey(runeKey('r'))
	if mr.(tuiModel).action.kind != "run" || mr.(tuiModel).action.id != "a" {
		t.Errorf("r deve setar action run para o selecionado, got %+v", mr.(tuiModel).action)
	}
	if cmd == nil {
		t.Error("r deve retornar cmd de quit")
	}
	me, _ := tuiTestModel().handleKey(runeKey('e'))
	if me.(tuiModel).action.kind != "edit" {
		t.Errorf("e deve setar action edit, got %+v", me.(tuiModel).action)
	}
	mq, _ := tuiTestModel().handleKey(runeKey('q'))
	if mq.(tuiModel).action.kind != "quit" {
		t.Errorf("q deve setar action quit, got %+v", mq.(tuiModel).action)
	}
}

func TestTUI_DeleteConfirmFlow(t *testing.T) {
	// x entra em confirmação; y retorna o cmd de delete; n cancela
	mx, _ := tuiTestModel().handleKey(runeKey('x'))
	if !mx.(tuiModel).confirm {
		t.Fatal("x deve entrar em modo de confirmação")
	}
	_, cmd := mx.(tuiModel).handleKey(runeKey('y'))
	if cmd == nil {
		t.Error("y na confirmação deve retornar cmd de delete")
	}
	mn, _ := mx.(tuiModel).handleKey(runeKey('n'))
	if mn.(tuiModel).confirm {
		t.Error("n deve cancelar a confirmação")
	}
}

