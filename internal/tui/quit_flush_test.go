package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/storage"
)

func TestCtrlCInReaderFlushesHistory(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const mangaID = "quit-flush-test-1"

	m := NewAppModel("dev")
	m.state = stateReader
	m.reader = NewReaderModel(mangaID, "Title", "c1", "1", []string{"c1", "c2"}, 0, -1, nil)
	m.reader.currentIdx, m.reader.total = 3, 5

	model, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("expected a cmd for ctrl+c in reader")
	}
	if _, ok := model.(AppModel); !ok {
		t.Fatalf("expected AppModel back, got %T", model)
	}

	collectMessages(cmd)

	h, ok := storage.GetHistory(mangaID, "")
	if !ok {
		t.Fatal("expected history saved before quit")
	}
	if h.ChapterID != "c1" || h.PageIndex != 3 {
		t.Errorf("expected history c1/page 3, got %s/%d", h.ChapterID, h.PageIndex)
	}
}

func TestCtrlCInSearchQuits(t *testing.T) {
	m := NewAppModel("dev")
	m.state = stateSearch

	_, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("expected quit cmd in search state")
	}
	if got := cmd(); got == nil {
		t.Fatal("expected a msg from quit")
	}
}

func TestReaderKeysCtrlCFlushesHistory(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const mangaID = "quit-flush-test-2"

	m := NewReaderModel(mangaID, "Title", "c1", "1", []string{"c1", "c2"}, 0, -1, nil)
	m.currentIdx, m.total = 2, 5

	model, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("expected a cmd for ctrl+c")
	}
	if _, ok := model.(ReaderModel); !ok {
		t.Fatalf("expected ReaderModel back, got %T", model)
	}

	collectMessages(cmd)

	h, ok := storage.GetHistory(mangaID, "")
	if !ok {
		t.Fatal("expected history saved before quit")
	}
	if h.ChapterID != "c1" || h.PageIndex != 2 {
		t.Errorf("expected history c1/page 2, got %s/%d", h.ChapterID, h.PageIndex)
	}
}

func TestReaderKeysCtrlCNoMangaQuitsDirectly(t *testing.T) {
	m := NewReaderModel("", "Title", "", "1", nil, 0, -1, nil)
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("expected quit cmd")
	}
}

func TestUpdateBannerPointsToCLI(t *testing.T) {
	m := NewAppModel("dev")
	m.updateAvailable = true
	m.updateVersion = "v9.9.9"
	m.state = stateSearch

	view := m.View().Content
	if strings.Contains(view, "Ctrl+u") {
		t.Error("banner still offers in-app install")
	}
	if !strings.Contains(view, "futon update") {
		t.Errorf("banner missing `futon update` hint, got:\n%s", view)
	}
}
