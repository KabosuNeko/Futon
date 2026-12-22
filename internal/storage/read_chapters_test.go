package storage

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func startHistory(t *testing.T, file string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	resetHistoryForTest()
	t.Cleanup(resetHistoryForTest)
	writeOtherWindow(t, file)
}

func readHistoryText(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".config", "futon", "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestReadChaptersSurviveReload(t *testing.T) {
	startHistory(t, `[]`)
	for _, ch := range []string{"c1", "c5"} { // c2 to c4 are skipped
		_ = SaveHistory("m", "M", "P", "", ch, "", 9)
		_ = MarkChapterRead("m", "P", ch)
		_ = MarkChapterRead("m", "P", ch)
	}
	_ = SaveHistory("m", "M", "P", "", "c6", "", 0)
	if err := FlushHistory(); err != nil {
		t.Fatal(err)
	}
	resetHistoryForTest()
	h, _ := GetHistory("m", "P")
	if h == nil || !slices.Equal(h.ReadChapters, []string{"c1", "c5"}) || h.ReadUpTo() != "" || h.ChapterID != "c6" {
		t.Errorf("history = %+v, want c1 and c5 read, at c6", h)
	}
}

// Files written before chapters were remembered must load, keep their marks
// and stay as they are until the manga is read again.
func TestOldHistoryKeepsItsReadMarks(t *testing.T) {
	startHistory(t, `[
		{"manga_id":"m","provider":"P","chapter_id":"c3","page_index":4,"updated_at":100},
		{"manga_id":"x","provider":"P","chapter_id":"x1","page_index":0,"updated_at":50}
	]`)
	if h, _ := GetHistory("m", "P"); h == nil || h.ReadUpTo() != "c3" || h.PageIndex != 4 {
		t.Fatalf("old entry = %+v, want everything before c3 read", h)
	}
	_ = SaveHistory("m", "M", "P", "", "c7", "", 0)
	_ = SaveHistory("m", "M", "P", "", "c7", "", 9)
	_ = MarkChapterRead("m", "P", "c7")
	_ = MarkChapterRead("x", "P", "x1")
	if err := FlushHistory(); err != nil {
		t.Fatal(err)
	}
	resetHistoryForTest()
	if h, _ := GetHistory("m", "P"); h == nil || h.ReadUpTo() != "c3" || !slices.Equal(h.ReadChapters, []string{"c7"}) {
		t.Errorf("continued entry = %+v, want before c3 and c7 read", h)
	}
	if h, _ := GetHistory("x", "P"); h == nil || h.ReadUpTo() != "x1" || !slices.Equal(h.ReadChapters, []string{"x1"}) {
		t.Errorf("finished old entry = %+v, want before x1 and x1 read", h)
	}
}

func TestUntouchedOldHistoryGainsNoFields(t *testing.T) {
	startHistory(t, `[{"manga_id":"m","provider":"P","chapter_id":"c3","page_index":4,"updated_at":100}]`)
	if err := FlushHistory(); err != nil {
		t.Fatal(err)
	}
	if text := readHistoryText(t); strings.Contains(text, "read_") {
		t.Errorf("an old entry was rewritten:\n%s", text)
	}
}

func TestWindowsCombineTheirReadChapters(t *testing.T) {
	const other = `[{"manga_id":"m","provider":"P","chapter_id":"c2","page_index":0,"updated_at":%AT%,"read_chapters":["c1","c2"],"read_before":"c0"}]`
	for name, at := range map[string]string{"other window older": "1", "other window newer": "99999999999"} {
		t.Run(name, func(t *testing.T) {
			startHistory(t, `[]`)
			_ = SaveHistory("m", "M", "P", "", "c9", "", 0)
			_ = MarkChapterRead("m", "P", "c9")
			writeOtherWindow(t, strings.Replace(other, "%AT%", at, 1))
			if err := FlushHistory(); err != nil {
				t.Fatal(err)
			}
			h, _ := GetHistory("m", "P")
			read := slices.Sorted(slices.Values(h.ReadChapters))
			if !slices.Equal(read, []string{"c1", "c2", "c9"}) || h.ReadUpTo() != "c0" {
				t.Errorf("history = %+v, want the chapters of both windows", h)
			}
		})
	}
}

func TestMigrateEntriesKeepsReadChapters(t *testing.T) {
	startHistory(t, `[
		{"manga_id":"https://gg.example/m","provider":"GG","chapter_id":"/m-3","updated_at":200,"read_chapters":["https://gg.example/m-2.html"],"read_before":"https://gg.example/m-1"},
		{"manga_id":"/m","provider":"QQ","chapter_id":"/m-9","updated_at":100,"read_chapters":["/m-9","/m-2"]}
	]`)
	if err := MigrateEntries(mergeGG); err != nil {
		t.Fatal(err)
	}
	h, _ := GetHistory("/m", "QQ")
	if h == nil || h.ChapterID != "/m-3" || h.ReadUpTo() != "/m-1" || !slices.Equal(slices.Sorted(slices.Values(h.ReadChapters)), []string{"/m-2", "/m-9"}) {
		t.Errorf("migrated = %+v, want the chapters of both entries with fixed IDs", h)
	}
}
