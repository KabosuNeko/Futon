package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/storage"
)

type savedEntry struct{ id, provider, title string }

func (e savedEntry) key() string { return e.provider + "/" + e.id }

func entryKeys(entries []savedEntry) []string {
	keys := []string{}
	for _, e := range entries {
		keys = append(keys, e.key())
	}
	return keys
}

// openSaved puts entries on disk in a new home and shows them in view.
func openSaved(t *testing.T, view searchView, entries []savedEntry) SearchModel {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	m := testSearchModel()
	m.view = view

	var loaded tea.Msg
	if view == viewFavorites {
		var favs []storage.FavoriteManga
		for _, e := range entries {
			favs = append(favs, storage.FavoriteManga{MangaID: e.id, Provider: e.provider, Title: e.title, CoverURL: "u"})
		}
		if err := storage.SaveUserData(&storage.UserData{Sources: []string{"MangaDex"}, Favorites: favs}); err != nil {
			t.Fatal(err)
		}
		loaded = favoritesLoadedMsg{favorites: favs}
	} else {
		left, err := storage.LoadAllHistory()
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range left { // by other tests
			if err := storage.DeleteHistory(h.MangaID, h.Provider); err != nil {
				t.Fatal(err)
			}
		}
		var history []storage.ReadHistory
		for _, e := range entries {
			if err := storage.SaveHistory(e.id, e.title, e.provider, "u", "c1", "1", 0); err != nil {
				t.Fatal(err)
			}
			history = append(history, storage.ReadHistory{MangaID: e.id, Provider: e.provider, MangaTitle: e.title, CoverURL: "u", ChapterID: "c1"})
		}
		if err := storage.FlushHistory(); err != nil {
			t.Fatal(err)
		}
		loaded = historyLoadedMsg{history: history}
	}
	return sendSearch(m, loaded)
}

func sendSearch(m SearchModel, msg tea.Msg) SearchModel {
	newM, _ := m.Update(msg)
	return newM.(SearchModel)
}

// deleteFocused presses ctrl+d and waits for the write, not for the timers
// started with it.
func deleteFocused(t *testing.T, m SearchModel) SearchModel {
	t.Helper()
	newM, cmd := m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	if len(shownKeys(newM.(SearchModel))) == len(shownKeys(m)) {
		return newM.(SearchModel) // nothing was focused
	}
	saved := make(chan storageSavedMsg, 1)
	var run func(tea.Cmd)
	run = func(cmd tea.Cmd) {
		switch msg := cmd().(type) {
		case tea.BatchMsg:
			for _, sub := range msg {
				go run(sub)
			}
		case storageSavedMsg:
			saved <- msg
		}
	}
	go run(cmd)
	select {
	case msg := <-saved:
		if msg.err != nil {
			t.Fatal(msg.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the delete was never saved")
	}
	return newM.(SearchModel)
}

func shownKeys(m SearchModel) []string {
	keys := []string{}
	if m.view == viewFavorites {
		for _, f := range m.favorites {
			keys = append(keys, f.Provider+"/"+f.MangaID)
		}
		return keys
	}
	for _, h := range m.history {
		keys = append(keys, h.Provider+"/"+h.MangaID)
	}
	return keys
}

// diskKeys reads the file itself: storage keeps history in memory too.
func diskKeys(t *testing.T, view searchView) []string {
	t.Helper()
	dir, err := storage.ConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	type entry struct {
		MangaID  string `json:"manga_id"`
		Provider string `json:"provider"`
	}
	var entries []entry
	if view == viewFavorites {
		var ud struct {
			Sources   []string `json:"sources"`
			Favorites []entry  `json:"favorites"`
		}
		readJSON(t, filepath.Join(dir, "userdata.json"), &ud)
		if !slices.Equal(ud.Sources, []string{"MangaDex"}) {
			t.Errorf("sources on disk = %v after a delete", ud.Sources)
		}
		entries = ud.Favorites
	} else {
		readJSON(t, filepath.Join(dir, "history.json"), &entries)
	}
	keys := []string{}
	for _, e := range entries {
		keys = append(keys, e.Provider+"/"+e.MangaID)
	}
	return keys
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatal(err)
	}
}

var savedViews = map[string]searchView{"favorites": viewFavorites, "history": viewHistory}

func TestDeleteRemovesTheFocusedEntry(t *testing.T) {
	// The first two share an ID and a title: only the source tells them apart.
	all := []savedEntry{
		{"same", "MangaDex", "Alpha"},
		{"same", "TruyenQQ", "Alpha"},
		{"b", "MangaDex", "Beta"},
		{"a2", "CuuTruyen", "Alpha Two"},
	}
	tests := []struct {
		name    string
		entries []savedEntry
		filter  string
		cursor  int
		deleted int // index into entries, -1 for none
		focused int // index into entries of the entry focused next, -1 for none
	}{
		{"first", all, "", 0, 0, 1},
		{"middle with the ID of the first", all, "", 1, 1, 2},
		{"last", all, "", 3, 3, 2},
		{"only", all[:1], "", 0, 0, -1},
		{"filtered first", all, "alpha", 0, 0, 1},
		{"filtered middle", all, "alpha", 1, 1, 3},
		{"filtered last", all, "alpha", 2, 3, 1},
		{"filtered only", all, "beta", 0, 2, -1},
		{"no match", all, "zzz", 0, -1, -1},
	}
	for viewName, view := range savedViews {
		for _, tt := range tests {
			t.Run(viewName+"/"+tt.name, func(t *testing.T) {
				m := openSaved(t, view, tt.entries)
				for _, r := range tt.filter {
					m = sendSearch(m, tea.KeyPressMsg{Code: r, Text: string(r)})
				}
				for range tt.cursor {
					m = sendSearch(m, tea.KeyPressMsg{Code: tea.KeyDown})
				}

				m = deleteFocused(t, m)

				want := entryKeys(tt.entries)
				if tt.deleted >= 0 {
					want = slices.Delete(want, tt.deleted, tt.deleted+1)
				}
				if got := shownKeys(m); !slices.Equal(got, want) {
					t.Errorf("list = %v, want %v", got, want)
				}
				onDisk := diskKeys(t, view)
				if view == viewHistory { // saved by time, not in list order
					slices.Sort(onDisk)
					slices.Sort(want)
				}
				if !slices.Equal(onDisk, want) {
					t.Errorf("on disk = %v, want %v", onDisk, want)
				}

				focused, ok := m.focusedManga()
				if ok != (tt.focused >= 0) {
					t.Fatalf("focused = %+v, %v", focused, ok)
				}
				if ok && focused.Provider+"/"+focused.ID != tt.entries[tt.focused].key() {
					t.Errorf("focused %s/%s, want %s", focused.Provider, focused.ID, tt.entries[tt.focused].key())
				}
			})
		}
	}
}

func TestDeleteFromTheEndKeepsTheCursorOnScreen(t *testing.T) {
	var entries []savedEntry
	for i := range 20 {
		entries = append(entries, savedEntry{fmt.Sprint("m", i), "MangaDex", fmt.Sprintf("Title %02d", i)})
	}
	for viewName, view := range savedViews {
		t.Run(viewName, func(t *testing.T) {
			m := openSaved(t, view, entries)
			m = sendSearch(m, tea.WindowSizeMsg{Width: 70, Height: 20}) // no preview: a title is on screen once
			for range len(entries) - 1 {
				m = sendSearch(m, tea.KeyPressMsg{Code: tea.KeyDown})
			}
			for left := len(entries) - 1; left > 0; left-- {
				m = deleteFocused(t, m)
				m.flashMsg = "" // it names the deleted title
				if want := "> " + entries[left-1].title; !strings.Contains(stripANSI(m.View().Content), want) {
					t.Fatalf("%d left: %q is not on screen:\n%s", left, want, stripANSI(m.View().Content))
				}
			}
			m = deleteFocused(t, m)
			if m.cursor != 0 || m.viewportStart != 0 || len(diskKeys(t, view)) != 0 {
				t.Errorf("empty list: cursor %d, viewport %d, on disk %v", m.cursor, m.viewportStart, diskKeys(t, view))
			}
		})
	}
}
