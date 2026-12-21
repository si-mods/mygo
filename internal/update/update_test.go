package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.3", 0},
		{"1.2.3", "1.2.10", -1},
		{"1.10.0", "1.9.9", 1},
		{"v2.0.0", "1.99.0", 1},
		{"1.2", "1.2.0", -1},
		{"1.0.0-beta.1", "1.0.0", -1},
		{"1.0.0-beta.2", "1.0.0-beta.10", -1},
		{"1.0.0-alpha", "1.0.0-beta", -1},
		{"1.0.0+build.5", "1.0.0", 0},
		{"99999999999999999999.0.0", "100000000000000000000.0.0", -1},
		{"1.0.0-99999999999999999999", "1.0.0-100000000000000000000", -1},
		{"1.0.0-99999999999999999999", "1.0.0--99999999999999999999", -1},
		{"1.0.0--2", "1.0.0--3", -1}, // hyphenated identifiers are words, not negative numbers
		{"1.01.2", "1.1.3", -1},      // fields equal as numbers leave the later ones to compare
		{"2024.1.15", "2024.01.16", -1},
		{"1.01.2", "1.1.2", 0},
	} {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
		if got := Compare(c.b, c.a); got != -c.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", c.b, c.a, got, -c.want)
		}
	}
}

func TestSignatures(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	pk, err := ParsePublicKey(base64.StdEncoding.EncodeToString(pub))
	if err != nil {
		t.Fatal(err)
	}
	sk, err := ParsePrivateKey(base64.StdEncoding.EncodeToString(priv))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("archive"))
	sig := Sign(sk, sum[:])
	if err := Verify(pk, sum[:], sig); err != nil {
		t.Fatal(err)
	}
	other := sha256.Sum256([]byte("tampered"))
	if Verify(pk, other[:], sig) == nil {
		t.Error("a tampered archive verified")
	}
	otherPub, _, _ := ed25519.GenerateKey(nil)
	if Verify(otherPub, sum[:], sig) == nil {
		t.Error("another key verified the signature")
	}
	if _, err := ParsePublicKey("not a key"); err == nil {
		t.Error("ParsePublicKey accepted garbage")
	}
}

func TestArchive(t *testing.T) {
	src := t.TempDir()
	write := func(name, content string, mode os.FileMode) {
		p := filepath.Join(src, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	write("App.app/Contents/MacOS/App", "binary", 0o755)
	write("App.app/Contents/Resources/data/a.txt", "a", 0o644)
	if runtime.GOOS != "windows" {
		if err := os.Symlink("data/a.txt", filepath.Join(src, "App.app/Contents/Resources/link")); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if err := WriteArchive(&buf, src, []string{"App.app"}); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if err := ExtractArchive(bytes.NewReader(buf.Bytes()), dst); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "App.app/Contents/Resources/data/a.txt")); err != nil || string(b) != "a" {
		t.Errorf("a.txt = %q, %v", b, err)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(filepath.Join(dst, "App.app/Contents/MacOS/App")); err != nil || info.Mode().Perm()&0o100 == 0 {
			t.Errorf("the executable lost its mode: %v", err)
		}
		if link, err := os.Readlink(filepath.Join(dst, "App.app/Contents/Resources/link")); err != nil || link != "data/a.txt" {
			t.Errorf("link = %q, %v", link, err)
		}
	}
}

// TestArchiveExecBits checks the modes that archives and deltas give
// files: their own, except on Windows, which has no exec bits, where
// programs and scripts get 0o755.
func TestArchiveExecBits(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no exec bits")
	}
	src := t.TempDir()
	files := map[string]string{"elf": "\x7fELF program", "macho": "\xcf\xfa\xed\xfe program", "script": "#!/bin/sh\n", "data": "text"}
	var names []string
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(src, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	modes := func() (archived, delta map[string]int64) {
		t.Helper()
		var buf bytes.Buffer
		if err := WriteArchive(&buf, src, names); err != nil {
			t.Fatal(err)
		}
		gz, err := gzip.NewReader(&buf)
		if err != nil {
			t.Fatal(err)
		}
		archived = map[string]int64{}
		for tr := tar.NewReader(gz); ; {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			archived[hdr.Name] = hdr.Mode
		}
		buf.Reset()
		if err := WriteDelta(&buf, "1", "2", t.TempDir(), src, names); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(t.TempDir(), "app")
		if err := ApplyDelta(bytes.NewReader(buf.Bytes()), int64(buf.Len()), "1", "2", t.TempDir(), out); err != nil {
			t.Fatal(err)
		}
		delta = map[string]int64{}
		for _, name := range names {
			info, err := os.Stat(filepath.Join(out, name))
			if err != nil {
				t.Fatal(err)
			}
			delta[name] = int64(info.Mode().Perm())
		}
		return archived, delta
	}

	// Elsewhere, a library without exec bits keeps its mode.
	all644 := map[string]int64{"elf": 0o644, "macho": 0o644, "script": 0o644, "data": 0o644}
	if archived, delta := modes(); !maps.Equal(archived, all644) || !maps.Equal(delta, all644) {
		t.Errorf("modes: archive %v, delta %v", archived, delta)
	}

	windowsHost = true
	defer func() { windowsHost = false }()
	want := map[string]int64{"elf": 0o755, "macho": 0o755, "script": 0o755, "data": 0o644}
	if archived, delta := modes(); !maps.Equal(archived, want) || !maps.Equal(delta, want) {
		t.Errorf("modes on Windows: archive %v, delta %v", archived, delta)
	}
}

func TestReleaseNotes(t *testing.T) {
	changelog := "# Changelog\n\nIntro.\n\n## 1.2.0 - 2026-09-19\n\nFaster.\n\n### Fixed\n- Drafts\n\n## 1.1.0\n- Tray\n"
	if got, _ := ReleaseNotes(changelog, "1.2.0"); got != "Faster.\n\n### Fixed\n- Drafts" {
		t.Errorf("notes = %q", got)
	}
	if got, _ := ReleaseNotes(changelog, "v1.1.0"); got != "- Tray" {
		t.Errorf("notes = %q", got)
	}
	if got, _ := ReleaseNotes(changelog, "1.3.0"); got != "" {
		t.Errorf("notes = %q", got)
	}

	// Keep a Changelog, with a Windows checkout's line endings.
	keep := "# Changelog\r\n\r\n## [Unreleased]\r\n\r\n- Soon\r\n\r\n## [1.2.0] - 2026-09-19\r\n\r\n- Faster\r\n\r\n## [v1.1.0](https://example.com/compare/v1.0.0...v1.1.0)\r\n- Tray\r\n"
	for version, want := range map[string]string{"1.2.0": "- Faster", "1.1.0": "- Tray", "Unreleased": "- Soon", "1.0.0": ""} {
		if got, _ := ReleaseNotes(keep, version); got != want {
			t.Errorf("notes of %s = %q, want %q", version, got, want)
		}
	}
}

// writeTestArchive writes an update archive of the entries given, in order:
// a file of its body, or a link to a target.
func writeTestArchive(t *testing.T, entries ...[3]string) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		kind, name, s := e[0], e[1], e[2]
		hdr := &tar.Header{Name: name, Mode: 0o644}
		switch kind {
		case "file":
			hdr.Typeflag, hdr.Size = tar.TypeReg, int64(len(s))
		case "link":
			hdr.Typeflag, hdr.Linkname = tar.TypeSymlink, s
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if kind == "file" {
			tw.Write([]byte(s))
		}
	}
	tw.Close()
	gz.Close()
	return &buf
}

// A chain of links whose texts each stay inside the app can still lead out
// of it; the archive unpacks through the app's folder as a root, so nothing
// is written outside.
func TestExtractArchiveLinkChain(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "app")
	os.MkdirAll(filepath.Join(base, "x"), 0o755)
	// "a" is the app's folder itself, so "a/l" -> "../x" is outside it
	ar := writeTestArchive(t, [3]string{"link", "a", "."}, [3]string{"link", "a/l", "../x"}, [3]string{"file", "a/l/evil", "!"})
	if err := ExtractArchive(ar, dir); err == nil {
		t.Fatal("unpacked through a chain of links")
	}
	if _, err := os.Stat(filepath.Join(base, "x", "evil")); err == nil {
		t.Fatal("a file was written outside the app")
	}
	// links that stay inside still unpack
	ok := writeTestArchive(t, [3]string{"file", "lib/real", "data"}, [3]string{"link", "lib/alias", "real"})
	if err := ExtractArchive(ok, t.TempDir()); err != nil {
		t.Fatalf("links inside the app: %v", err)
	}
}

// An archive that unpacks to more than MaxUnpackedSize is refused.
func TestExtractArchiveLimit(t *testing.T) {
	old := MaxUnpackedSize
	MaxUnpackedSize = 10
	defer func() { MaxUnpackedSize = old }()
	if err := ExtractArchive(writeTestArchive(t, [3]string{"file", "a", "12345"}, [3]string{"file", "b", "12345"}), t.TempDir()); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
	if err := ExtractArchive(writeTestArchive(t, [3]string{"file", "a", "123456"}, [3]string{"file", "b", "12345"}), t.TempDir()); err == nil {
		t.Fatal("over the limit, unpacked")
	}
}

// A file's signature holds for what it is, and for nothing that differs
// in a field: another app signed with the same key, another target or
// version, or a delta from another version.
func TestVerifyFile(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	sum := sha256.Sum256([]byte("archive"))
	f := File{App: "com.example.app", Kind: "delta", Target: "darwin-arm64", Version: "1.1.0", From: "1.0.0"}
	sig := SignFile(priv, f, sum[:])
	if err := VerifyFile(pub, f, sum[:], sig); err != nil {
		t.Fatal(err)
	}
	for _, other := range []File{
		{App: "com.example.other", Kind: f.Kind, Target: f.Target, Version: f.Version, From: f.From},
		{App: f.App, Kind: "archive", Target: f.Target, Version: f.Version, From: f.From},
		{App: f.App, Kind: f.Kind, Target: "darwin-amd64", Version: f.Version, From: f.From},
		{App: f.App, Kind: f.Kind, Target: f.Target, Version: "1.2.0", From: f.From},
		{App: f.App, Kind: f.Kind, Target: f.Target, Version: f.Version, From: "0.9.0"},
	} {
		if VerifyFile(pub, other, sum[:], sig) == nil {
			t.Errorf("signed as %+v, verified as %+v", f, other)
		}
	}
	if VerifyFile(pub, f, sum[:], Sign(priv, sum[:])) == nil {
		t.Error("the bare signature of the digest verified as the file's")
	}
}
