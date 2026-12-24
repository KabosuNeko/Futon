package export

import (
	"archive/zip"
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestExportImagesToCBZ(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "futon_export_test_*")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	fakeImg1 := []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00")
	fakeImg2 := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01")
	images := [][]byte{fakeImg1, fakeImg2}

	targetPath, err := ExportImagesToCBZ("One / Piece: Test", "100.5", images, tempDir)
	if err != nil {
		t.Fatalf("ExportImagesToCBZ error: %v", err)
	}

	if !strings.HasSuffix(targetPath, "One - Piece- Test_Chap_100.5.cbz") {
		t.Errorf("unexpected filename: %s", targetPath)
	}

	// Verify zip contents
	zr, err := zip.OpenReader(targetPath)
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	defer zr.Close()

	foundEntries := make(map[string]bool)
	var comicInfoContent string
	for _, f := range zr.File {
		foundEntries[f.Name] = true
		if f.Name == "ComicInfo.xml" {
			rc, err := f.Open()
			if err == nil {
				b, _ := io.ReadAll(rc)
				comicInfoContent = string(b)
				rc.Close()
			}
		}
	}

	if !foundEntries["ComicInfo.xml"] {
		t.Errorf("missing ComicInfo.xml in cbz")
	}
	if !foundEntries["001.jpg"] {
		t.Errorf("missing 001.jpg in cbz")
	}
	if !foundEntries["002.png"] {
		t.Errorf("missing 002.png in cbz")
	}

	if !strings.Contains(comicInfoContent, "<Series>One / Piece: Test</Series>") {
		t.Errorf("ComicInfo missing series title, got:\n%s", comicInfoContent)
	}
	if !strings.Contains(comicInfoContent, "<PageCount>2</PageCount>") {
		t.Errorf("ComicInfo missing page count 2, got:\n%s", comicInfoContent)
	}
}

func TestSanitizeFilename(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"Manga/Title: Episode 1", "Manga-Title- Episode 1"},
		{"<Illegal> | * \" ? \\", "-Illegal- - - - - -"},
		{"", "Untitled"},
		{"  Spaces  ", "Spaces"},
	}

	for _, c := range cases {
		if got := SanitizeFilename(c.input); got != c.want {
			t.Errorf("SanitizeFilename(%q) = %q, want %q", c.input, got, c.want)
		}
	}
}

func TestGetDefaultExportDir(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DOWNLOAD_DIR", "")
	dir, err := GetDefaultExportDir()
	if err != nil {
		t.Fatalf("GetDefaultExportDir error: %v", err)
	}
	if !strings.HasSuffix(dir, filepath.Join("Downloads", "Futon")) {
		t.Errorf("unexpected export dir: %s", dir)
	}
}

func TestExportFailsWithoutADownloadFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DOWNLOAD_DIR", "")
	if err := os.WriteFile(filepath.Join(home, "Downloads"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	path, err := ExportImagesToCBZ("T", "1", [][]byte{[]byte("\xff\xd8\xff\xe0")}, "")
	if files, _ := filepath.Glob("*"); err == nil || len(files) > 0 {
		t.Errorf("exported to %q (%v), files in the working folder: %v; want an error", path, err, files)
	}
}

func TestDetectImageExt(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"jpeg", []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01"), "jpg"},
		{"png", []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), "png"},
		{"gif", []byte("GIF89a\x01\x00\x01\x00"), "gif"},
		{"webp", []byte("RIFF\x00\x00\x00\x00WEBPVP8 "), "webp"},
		{"unknown", []byte("not an image"), "jpg"},
	}

	for _, c := range cases {
		if got := DetectImageExt(c.data); got != c.want {
			t.Errorf("DetectImageExt(%s) = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestExportEscapesXMLMetadata(t *testing.T) {
	dir := t.TempDir()
	images := [][]byte{[]byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01")}

	path, err := ExportImagesToCBZ("Tom & Jerry", "1&2", images, dir)
	if err != nil {
		t.Fatalf("ExportImagesToCBZ error: %v", err)
	}

	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	defer zr.Close()

	var comicInfo string
	for _, f := range zr.File {
		if f.Name != "ComicInfo.xml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open ComicInfo.xml: %v", err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read ComicInfo.xml: %v", err)
		}
		comicInfo = string(data)
	}

	for _, want := range []string{
		"<Series>Tom &amp; Jerry</Series>",
		"<Title>Chapter 1&amp;2</Title>",
		"<Number>1</Number>",
	} {
		if !strings.Contains(comicInfo, want) {
			t.Errorf("ComicInfo.xml missing %q:\n%s", want, comicInfo)
		}
	}
}

func TestExportImagesToCBZRejectsMissingPage(t *testing.T) {
	dir := t.TempDir()
	jpg := []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01")
	if _, err := ExportImagesToCBZ("T", "1", [][]byte{jpg, nil, jpg}, dir); err == nil {
		t.Fatal("expected an error for a missing page")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Errorf("failed export left files behind: %v", entries)
	}
}

func TestExportKeepsOriginalTitleInComicInfo(t *testing.T) {
	jpg := []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01")
	path, err := ExportImagesToCBZ("Re:Zero / Arc 1", "1", [][]byte{jpg}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	rc, err := zr.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(rc)
	rc.Close()
	if !strings.Contains(string(data), "<Series>Re:Zero / Arc 1</Series>") {
		t.Errorf("ComicInfo.xml lost the original title:\n%s", data)
	}
}

func TestChapterFileLabel(t *testing.T) {
	for in, want := range map[string]string{
		"12":        "Chap_12",
		"100.5":     "Chap_100.5",
		"Chương 12": "Chương 12",
		"Chap 150":  "Chap 150",
		"":          "unknown",
	} {
		if got := ChapterFileLabel(in); got != want {
			t.Errorf("ChapterFileLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCBZNameDoesNotRepeatChapterWord(t *testing.T) {
	path, err := ExportImagesToCBZ("Blue Lock", "Chương 1", [][]byte{[]byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01")}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(path, "Blue Lock_Chương 1.cbz") {
		t.Errorf("path = %q, want Blue Lock_Chương 1.cbz", path)
	}
}

func TestShortPathUsesTilde(t *testing.T) {
	t.Setenv("HOME", "/home/someone")
	if got := ShortPath("/home/someone/Downloads/Futon/x.cbz"); got != "~/Downloads/Futon/x.cbz" {
		t.Errorf("ShortPath = %q", got)
	}
	if got := ShortPath("/tmp/x.cbz"); got != "/tmp/x.cbz" {
		t.Errorf("ShortPath outside home = %q", got)
	}
}

func TestFileStemFitsNameLimitAndKeepsChapter(t *testing.T) {
	title := "Chuyển Sinh Thành Thất Hoàng Tử Tôi Quyết Định Sống Cuộc Đời Bình Thường Ở Thế Giới Khác"
	long := strings.Repeat(title+" ", 3)

	if got := FileStem(title, title+" Chapter 12"); got != title+"_Chapter 12" {
		t.Errorf("repeated title not dropped: %q", got)
	}
	a, b := FileStem(long, "Chương 1"), FileStem(long, "Chương 2")
	if len(a) > maxNameBytes || a == b || !strings.HasSuffix(a, "_Chương 1") {
		t.Errorf("long title: %d bytes %q / %q", len(a), a, b)
	}
	if !utf8.ValidString(a) {
		t.Error("a character was split")
	}

	// The real failure: this export used to hit "file name too long".
	jpg := []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01")
	if _, err := ExportImagesToCBZ(long, long+" Chapter 12", [][]byte{jpg}, t.TempDir()); err != nil {
		t.Fatalf("export with a long title: %v", err)
	}
}

func TestDownloadsDirFollowsXDGUserDirs(t *testing.T) {
	home, cfg := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_DOWNLOAD_DIR", "")

	if got := downloadsDir(home); got != filepath.Join(home, "Downloads") {
		t.Errorf("no user-dirs: %q", got)
	}
	os.WriteFile(filepath.Join(cfg, "user-dirs.dirs"), []byte("# comment\nXDG_DOWNLOAD_DIR=\"$HOME/Tải xuống\"\n"), 0o644)
	if got := downloadsDir(home); got != filepath.Join(home, "Tải xuống") {
		t.Errorf("localized: %q", got)
	}
	os.WriteFile(filepath.Join(cfg, "user-dirs.dirs"), []byte("XDG_DOWNLOAD_DIR=\"$HOME/\"\n"), 0o644)
	if got := downloadsDir(home); got != filepath.Join(home, "Downloads") {
		t.Errorf("disabled entry must fall back: %q", got)
	}
	t.Setenv("XDG_DOWNLOAD_DIR", "/data/dl")
	if got := downloadsDir(home); got != "/data/dl" {
		t.Errorf("env override: %q", got)
	}
}

func TestFileStemDropsTitleOnlyAtWordBoundary(t *testing.T) {
	if got := FileStem("One", "Oneshot"); got != "One_Oneshot" {
		t.Errorf("FileStem(One, Oneshot) = %q, want the label kept whole", got)
	}
	if got := FileStem("One", "One - Chapter 2"); got != "One_Chapter 2" {
		t.Errorf("FileStem(One, One - Chapter 2) = %q", got)
	}
}

func TestSanitizeFilenameDropsLeadingDots(t *testing.T) {
	for in, want := range map[string]string{"..": "Untitled", ".": "Untitled", " .. ": "Untitled", ".hidden": "hidden", "Dr. Stone": "Dr. Stone", "...Ah": "Ah"} {
		if got := SanitizeFilename(in); got != want {
			t.Errorf("SanitizeFilename(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestChapterNumber(t *testing.T) {
	for label, want := range map[string]string{
		"12": "12", "1.5": "1.5", "0": "0", "Chương 1.5": "1.5", "Chap 01": "1", "Chap 16: 3 người": "16",
		"20th Century Boys Chapter 7": "7", "S2 CH.40": "40", "Oneshot": "", "Punch 3": "",
	} {
		if got := ChapterNumber(label); got != want {
			t.Errorf("ChapterNumber(%q) = %q, want %q", label, got, want)
		}
	}
}

func TestComicInfoReadsNumberFromLabel(t *testing.T) {
	for label, want := range map[string]string{
		"Chương 12": "<Title>Chương 12</Title>\n  <Series>T</Series>\n  <Number>12</Number>\n",
		"Oneshot":   "<Title>Oneshot</Title>\n  <Series>T</Series>\n  <PageCount>",
	} {
		var b bytes.Buffer
		if err := writeCBZ(&b, "T", label, nil); err != nil {
			t.Fatal(err)
		}
		zr, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
		if err != nil {
			t.Fatal(err)
		}
		info, err := fs.ReadFile(zr, "ComicInfo.xml")
		if err != nil || !strings.Contains(string(info), want) {
			t.Errorf("%s: ComicInfo = %s, %v", label, info, err)
		}
	}
}

func TestFileStemKeepsLongChaptersApart(t *testing.T) {
	long := strings.Repeat("những ngày mưa ", 10)
	a, b := FileStem("T", long+"Chap 1"), FileStem("T", long+"Chap 2")
	if a == b || len(a) > maxNameBytes {
		t.Errorf("stems = %q, %q", a, b)
	}
}
