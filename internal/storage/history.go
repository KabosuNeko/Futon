package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"
)

type ReadHistory struct {
	MangaID       string `json:"manga_id"`
	MangaTitle    string `json:"manga_title,omitempty"`
	Provider      string `json:"provider,omitempty"`
	CoverURL      string `json:"cover_url,omitempty"`
	ChapterID     string `json:"chapter_id"`
	ChapterNumber string `json:"chapter_number,omitempty"`
	PageIndex     int    `json:"page_index"`
	UpdatedAt     int64  `json:"updated_at"`
	// ReadChapters are the chapters read to their last page. It is nil in an
	// entry written before Futon kept them: there, every chapter before
	// ChapterID counts as read.
	ReadChapters []string `json:"read_chapters,omitzero"`
	// ReadBefore keeps the ChapterID of such an entry once reading goes on.
	ReadBefore string `json:"read_before,omitempty"`
}

// ReadUpTo is the chapter before which every chapter counts as read, or "".
func (h ReadHistory) ReadUpTo() string {
	if h.ReadChapters == nil {
		return h.ChapterID
	}
	return h.ReadBefore
}

// addRead takes in the chapters that another copy of the same entry has as read.
func (h *ReadHistory) addRead(other ReadHistory) {
	if other.ReadChapters == nil {
		return
	}
	if h.ReadChapters == nil {
		h.ReadChapters = []string{}
	}
	for _, id := range other.ReadChapters {
		if !slices.Contains(h.ReadChapters, id) {
			h.ReadChapters = append(h.ReadChapters, id)
		}
	}
	if h.ReadBefore == "" {
		h.ReadBefore = other.ReadBefore
	}
}

var (
	historyMu     sync.Mutex
	historyCache  map[string]ReadHistory // keyed by historyKey
	historyLoaded bool
	flushTimer    *time.Timer
	// historyDeleted holds when a key was removed in this session, so merging
	// the file written by another Futon window does not bring it back, unless
	// that window read the manga again later.
	historyDeleted = map[string]int64{}
	// flushMu serializes flushes: the debounce timer and an explicit flush
	// may run together, and an older snapshot must not be renamed in last.
	flushMu sync.Mutex
)

const flushDelay = 2 * time.Second

// historyKey identifies a manga across sources: manga IDs are only unique
// within one provider. Entries written before the provider was recorded have
// an empty provider and are found through the legacy key.
func historyKey(mangaID, provider string) string {
	return provider + "\x00" + mangaID
}

func historyPath() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "history.json"), nil
}

// readHistoryFile returns the saved entries, none when there is no file yet.
func readHistoryFile() ([]ReadHistory, error) {
	path, err := historyPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("đọc file history: %w", err)
	}
	var entries []ReadHistory
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("parse history JSON: %w", err)
	}
	return entries, nil
}

func loadHistory() error {
	if historyLoaded {
		return nil
	}

	entries, err := readHistoryFile()
	if err != nil {
		return err
	}
	historyCache = make(map[string]ReadHistory, len(entries))
	for _, e := range entries {
		historyCache[historyKey(e.MangaID, e.Provider)] = e
	}
	historyLoaded = true
	return nil
}

// SaveHistory updates reading progress in memory and schedules background persistence.
func SaveHistory(mangaID, mangaTitle, provider, coverURL, chapterID, chapterNumber string, pageIndex int) error {
	if mangaID == "" || chapterID == "" {
		return nil
	}

	historyMu.Lock()
	defer historyMu.Unlock()

	if err := loadHistory(); err != nil {
		return err
	}

	read, readBefore := []string{}, ""
	if old, ok := lookupHistory(mangaID, provider); ok {
		readBefore = old.ReadUpTo()
		if old.ReadChapters != nil {
			read = old.ReadChapters
		}
		if mangaTitle == "" {
			mangaTitle = old.MangaTitle
		}
		if chapterNumber == "" {
			chapterNumber = old.ChapterNumber
		}
		if coverURL == "" {
			coverURL = old.CoverURL
		}
	}
	// Re-key a legacy provider-less entry now that the provider is known.
	forgetHistory(historyKey(mangaID, ""))
	delete(historyDeleted, historyKey(mangaID, provider))

	historyCache[historyKey(mangaID, provider)] = ReadHistory{
		MangaID:       mangaID,
		MangaTitle:    mangaTitle,
		Provider:      provider,
		CoverURL:      coverURL,
		ChapterID:     chapterID,
		ChapterNumber: chapterNumber,
		PageIndex:     pageIndex,
		UpdatedAt:     time.Now().Unix(),
		ReadChapters:  read,
		ReadBefore:    readBefore,
	}

	scheduleFlush()
	return nil
}

// MarkChapterRead records that a chapter of a manga in history was read to
// its last page.
func MarkChapterRead(mangaID, provider, chapterID string) error {
	historyMu.Lock()
	defer historyMu.Unlock()

	if err := loadHistory(); err != nil {
		return err
	}
	h, ok := lookupHistory(mangaID, provider)
	if !ok || slices.Contains(h.ReadChapters, chapterID) {
		return nil
	}
	h.ReadBefore = h.ReadUpTo()
	h.ReadChapters = append(h.ReadChapters, chapterID)
	historyCache[historyKey(h.MangaID, h.Provider)] = h
	scheduleFlush()
	return nil
}

// lookupHistory finds the entry for (mangaID, provider), falling back to a
// legacy entry saved without a provider. Callers hold historyMu.
func lookupHistory(mangaID, provider string) (ReadHistory, bool) {
	if h, ok := historyCache[historyKey(mangaID, provider)]; ok {
		return h, true
	}
	h, ok := historyCache[historyKey(mangaID, "")]
	return h, ok
}

// SetHistoryCover fills in the cover of an entry saved without one, keeping
// its reading position and time.
func SetHistoryCover(mangaID, provider, coverURL string) error {
	historyMu.Lock()
	defer historyMu.Unlock()

	if err := loadHistory(); err != nil {
		return err
	}
	h, ok := lookupHistory(mangaID, provider)
	if !ok || h.CoverURL == coverURL {
		return nil
	}
	h.CoverURL = coverURL
	historyCache[historyKey(h.MangaID, h.Provider)] = h
	scheduleFlush()
	return nil
}

func GetHistory(mangaID, provider string) (*ReadHistory, bool) {
	historyMu.Lock()
	defer historyMu.Unlock()

	if err := loadHistory(); err != nil {
		return nil, false
	}

	h, ok := lookupHistory(mangaID, provider)
	if !ok {
		return nil, false
	}

	return &h, true
}

// LoadAllHistory returns all reading history records sorted newest first.
func LoadAllHistory() ([]ReadHistory, error) {
	historyMu.Lock()
	defer historyMu.Unlock()

	if err := loadHistory(); err != nil {
		return nil, err
	}

	return sortedHistory(), nil
}

// sortedHistory returns the cache newest first, with a stable tie-break so
// the file on disk does not reshuffle on every flush. Callers hold historyMu.
func sortedHistory() []ReadHistory {
	entries := make([]ReadHistory, 0, len(historyCache))
	for _, e := range historyCache {
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].UpdatedAt != entries[j].UpdatedAt {
			return entries[i].UpdatedAt > entries[j].UpdatedAt
		}
		return historyKey(entries[i].MangaID, entries[i].Provider) < historyKey(entries[j].MangaID, entries[j].Provider)
	})
	return entries
}

// forgetHistory removes an entry for good. Callers hold historyMu.
func forgetHistory(key string) {
	delete(historyCache, key)
	historyDeleted[key] = time.Now().Unix()
}

// mergeHistoryFromDisk takes in entries that another Futon window wrote since
// this one loaded the file: missing ones, and newer ones for the same manga.
// Chapters read in either window stay read.
// A missing or unreadable file leaves the cache as it is. Callers hold
// historyMu.
func mergeHistoryFromDisk() {
	entries, err := readHistoryFile()
	if err != nil {
		return
	}
	for _, e := range entries {
		key := historyKey(e.MangaID, e.Provider)
		if at, deleted := historyDeleted[key]; deleted && e.UpdatedAt <= at {
			continue
		}
		cur, ok := historyCache[key]
		if ok && cur.UpdatedAt >= e.UpdatedAt {
			cur, e = e, cur
		}
		e.addRead(cur)
		historyCache[key] = e
	}
}

func FlushHistory() error {
	flushMu.Lock()
	defer flushMu.Unlock()

	historyMu.Lock()
	// Flushing before anything has read the file must not overwrite it with a
	// snapshot of the still-empty cache.
	if err := loadHistory(); err != nil {
		historyMu.Unlock()
		return err
	}
	mergeHistoryFromDisk()
	snapshot := sortedHistory()
	historyMu.Unlock()

	path, err := historyPath()
	if err != nil {
		return err
	}

	if err := writeJSON(path, snapshot); err != nil {
		return fmt.Errorf("ghi file history: %w", err)
	}
	return nil
}

func DeleteHistory(mangaID, provider string) error {
	if mangaID == "" {
		return nil
	}

	historyMu.Lock()
	if err := loadHistory(); err != nil {
		historyMu.Unlock()
		return err
	}

	forgetHistory(historyKey(mangaID, provider))
	historyMu.Unlock()

	return FlushHistory()
}

// Debounce disk writes: restart timer on every call, write 2s after the last update.
func scheduleFlush() {
	if flushTimer != nil {
		flushTimer.Stop()
	}
	// An error is not printed here, over the interface: the flush at exit
	// tries again and reports it.
	flushTimer = time.AfterFunc(flushDelay, func() { _ = FlushHistory() })
}
